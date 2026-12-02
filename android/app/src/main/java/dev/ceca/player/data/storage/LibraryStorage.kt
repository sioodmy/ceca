package dev.ceca.player.data.storage

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.DocumentsContract
import androidx.documentfile.provider.DocumentFile
import dev.ceca.player.data.model.LibrarySource
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import java.util.concurrent.ConcurrentHashMap

data class SnapshottedDatabase(
    val file: File,
    val fingerprint: String,
)

/**
 * Resolves `ceca.db`, `.opus` tracks, `cover.jpg` covers, and `.yaml` synced lyrics
 * using either direct filesystem access (preferred, instant) or Android SAF tree URIs.
 * Zero dependency on Android MediaStore.
 */
class LibraryStorage(private val context: Context) {

    private val safUriCache = ConcurrentHashMap<String, Uri>()

    fun hasAllFilesAccess(): Boolean {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Environment.isExternalStorageManager()
        } else {
            true
        }
    }

    /**
     * Checks common synced library locations when direct filesystem access is granted.
     */
    fun discoverDefaultDirectSource(): LibrarySource.DirectDirectory? {
        if (!hasAllFilesAccess()) return null
        val root = Environment.getExternalStorageDirectory()
        val candidates = listOf(
            File(root, "Music"),
            File(root, "Ceca"),
            File(root, "ceca"),
            File(root, "Music/ceca"),
            File(root, "Documents/Music"),
            root,
        )
        for (dir in candidates) {
            val db = File(dir, "ceca.db")
            if (db.isFile && db.canRead()) {
                return LibrarySource.DirectDirectory(dir.absolutePath)
            }
        }
        return null
    }

    /**
     * Converts a SAF tree URI on primary external storage into a direct directory path when possible.
     * Example: `content://com.android.externalstorage.documents/tree/primary%3AMusic` -> `/storage/emulated/0/Music`
     */
    fun tryResolveTreeUriToDirect(treeUri: Uri): LibrarySource.DirectDirectory? {
        if (!hasAllFilesAccess()) return null
        if (treeUri.authority != "com.android.externalstorage.documents") return null
        val docId = runCatching { DocumentsContract.getTreeDocumentId(treeUri) }.getOrNull() ?: return null
        val split = docId.split(':', limit = 2)
        if (split.size != 2) return null
        val volume = split[0]
        val relPath = split[1]

        val baseDir = if (volume.equals("primary", ignoreCase = true)) {
            Environment.getExternalStorageDirectory()
        } else {
            File("/storage/$volume")
        }

        val target = if (relPath.isEmpty()) baseDir else File(baseDir, relPath)
        return if (target.isDirectory && target.canRead()) {
            LibrarySource.DirectDirectory(target.absolutePath)
        } else {
            null
        }
    }

    fun hasCecaDatabase(source: LibrarySource): Boolean = when (source) {
        is LibrarySource.DirectDirectory -> File(source.path, "ceca.db").let { it.isFile && it.canRead() }
        is LibrarySource.SafTree -> resolveSafRelativeUri(Uri.parse(source.treeUriString), "ceca.db") != null
    }

    fun clearCaches() {
        safUriCache.clear()
    }

    /**
     * Copies `ceca.db` into app cache when its fingerprint changes so Syncthing never encounters
     * SQLite file locks and SAF streams can be queried natively by SQLiteDatabase.
     */
    fun snapshotDatabase(source: LibrarySource): SnapshottedDatabase? {
        val snapshotDir = File(context.cacheDir, "ceca_db").apply { mkdirs() }
        val targetDb = File(snapshotDir, "ceca.db")
        val targetWal = File(snapshotDir, "ceca.db-wal")
        val targetShm = File(snapshotDir, "ceca.db-shm")
        val fingerprintFile = File(snapshotDir, "fingerprint.txt")

        return when (source) {
            is LibrarySource.DirectDirectory -> {
                val srcDb = File(source.path, "ceca.db")
                if (!srcDb.isFile || !srcDb.canRead()) return null
                val srcWal = File(source.path, "ceca.db-wal")
                val fp = buildString {
                    append("dir:")
                    append(source.path)
                    append('|')
                    append(srcDb.length())
                    append('|')
                    append(srcDb.lastModified())
                    if (srcWal.isFile) {
                        append("|wal:")
                        append(srcWal.length())
                        append(':')
                        append(srcWal.lastModified())
                    }
                }
                if (targetDb.isFile && fingerprintFile.isFile && fingerprintFile.readText() == fp) {
                    return SnapshottedDatabase(targetDb, fp)
                }
                targetWal.delete()
                targetShm.delete()
                srcDb.copyTo(targetDb, overwrite = true)
                if (srcWal.isFile && srcWal.canRead()) {
                    srcWal.copyTo(targetWal, overwrite = true)
                }
                fingerprintFile.writeText(fp)
                SnapshottedDatabase(targetDb, fp)
            }

            is LibrarySource.SafTree -> {
                val treeUri = Uri.parse(source.treeUriString)
                val dbUri = resolveSafRelativeUri(treeUri, "ceca.db") ?: return null
                val doc = DocumentFile.fromSingleUri(context, dbUri)
                val fp = "saf:${source.treeUriString}|${doc?.length() ?: -1}|${doc?.lastModified() ?: -1}"
                if (targetDb.isFile && fingerprintFile.isFile && fingerprintFile.readText() == fp) {
                    return SnapshottedDatabase(targetDb, fp)
                }
                targetWal.delete()
                targetShm.delete()
                context.contentResolver.openInputStream(dbUri)?.use { input ->
                    targetDb.outputStream().use { output -> input.copyTo(output) }
                } ?: return null

                val walUri = resolveSafRelativeUri(treeUri, "ceca.db-wal")
                if (walUri != null) {
                    runCatching {
                        context.contentResolver.openInputStream(walUri)?.use { input ->
                            targetWal.outputStream().use { output -> input.copyTo(output) }
                        }
                    }
                }
                fingerprintFile.writeText(fp)
                SnapshottedDatabase(targetDb, fp)
            }
        }
    }

    fun resolveTrackUri(source: LibrarySource, relativePath: String): Uri? {
        val normalized = normalizeRelativePath(relativePath)
        return when (source) {
            is LibrarySource.DirectDirectory -> {
                val file = File(source.path, normalized)
                Uri.fromFile(file)
            }
            is LibrarySource.SafTree -> {
                resolveSafRelativeUri(Uri.parse(source.treeUriString), normalized)
            }
        }
    }

    fun resolveCoverModel(
        source: LibrarySource,
        coverPath: String?,
        fallbackTrackPath: String?,
    ): Any? {
        val candidates = buildList {
            if (!coverPath.isNullOrBlank()) add(normalizeRelativePath(coverPath))
            if (!fallbackTrackPath.isNullOrBlank()) {
                val dir = normalizeRelativePath(fallbackTrackPath).substringBeforeLast('/', "")
                if (dir.isNotEmpty()) {
                    add("$dir/cover.jpg")
                    add("$dir/cover.png")
                }
            }
        }
        return when (source) {
            is LibrarySource.DirectDirectory -> {
                candidates.asSequence()
                    .map { File(source.path, it) }
                    .firstOrNull { it.isFile }
            }
            is LibrarySource.SafTree -> {
                val treeUri = Uri.parse(source.treeUriString)
                candidates.asSequence()
                    .mapNotNull { resolveSafRelativeUri(treeUri, it) }
                    .firstOrNull()
            }
        }
    }

    fun readLyricsText(
        source: LibrarySource,
        lyricsPath: String?,
        trackFilePath: String,
        trackTitle: String,
    ): String? {
        val normalizedTrack = normalizeRelativePath(trackFilePath)
        val trackDir = normalizedTrack.substringBeforeLast('/', "")
        val trackStem = normalizedTrack.substringBeforeLast('.')

        val candidates = linkedSetOf<String>()
        if (!lyricsPath.isNullOrBlank()) {
            candidates += normalizeRelativePath(lyricsPath)
        }
        candidates += "$trackStem.yaml"
        if (trackDir.isNotEmpty()) {
            candidates += "$trackDir/$trackTitle.yaml"
        }
        candidates += "$trackStem.lrc"

        for (candidate in candidates) {
            val text = readTextFile(source, candidate)
            if (!text.isNullOrBlank()) return text
        }
        return null
    }

    private fun readTextFile(source: LibrarySource, relativePath: String): String? = when (source) {
        is LibrarySource.DirectDirectory -> {
            val file = File(source.path, relativePath)
            if (file.isFile && file.canRead()) {
                runCatching { file.readText(Charsets.UTF_8) }.getOrNull()
            } else {
                null
            }
        }
        is LibrarySource.SafTree -> {
            val uri = resolveSafRelativeUri(Uri.parse(source.treeUriString), relativePath) ?: return null
            runCatching {
                context.contentResolver.openInputStream(uri)?.bufferedReader(Charsets.UTF_8)?.use { it.readText() }
            }.getOrNull()
        }
    }

    fun loadCoverArtworkBytes(coverModel: Any?, maxDimension: Int = 512): ByteArray? {
        if (coverModel == null) return null
        return runCatching {
            val openStream: () -> InputStream? = when (coverModel) {
                is File -> { { if (coverModel.isFile) coverModel.inputStream() else null } }
                is Uri -> { { context.contentResolver.openInputStream(coverModel) } }
                else -> return null
            }

            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            openStream()?.use { BitmapFactory.decodeStream(it, null, bounds) }
            if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null

            var sampleSize = 1
            while (bounds.outWidth / sampleSize > maxDimension * 2 ||
                bounds.outHeight / sampleSize > maxDimension * 2
            ) {
                sampleSize *= 2
            }

            val opts = BitmapFactory.Options().apply { inSampleSize = sampleSize }
            val bitmap = openStream()?.use { BitmapFactory.decodeStream(it, null, opts) } ?: return null
            try {
                ByteArrayOutputStream().use { out ->
                    bitmap.compress(Bitmap.CompressFormat.JPEG, 88, out)
                    out.toByteArray()
                }
            } finally {
                bitmap.recycle()
            }
        }.getOrNull()
    }

    /**
     * Fast O(1) SAF URI construction for ExternalStorageProvider (`treeDocId + "/" + relPath`),
     * with automatic recursive DocumentFile lookup fallback for third-party document providers.
     */
    private fun resolveSafRelativeUri(treeUri: Uri, relativePath: String): Uri? {
        val clean = normalizeRelativePath(relativePath)
        val cacheKey = "$treeUri|$clean"
        safUriCache[cacheKey]?.let { return it }

        // Fast path for standard Android ExternalStorageProvider
        if (treeUri.authority == "com.android.externalstorage.documents") {
            val treeDocId = runCatching { DocumentsContract.getTreeDocumentId(treeUri) }.getOrNull()
            if (treeDocId != null) {
                val targetDocId = if (treeDocId.endsWith(":") || treeDocId.endsWith("/")) {
                    "$treeDocId$clean"
                } else {
                    "$treeDocId/$clean"
                }
                val directUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, targetDocId)
                if (safUriExists(directUri)) {
                    safUriCache[cacheKey] = directUri
                    return directUri
                }
            }
        }

        // Fallback: traverse segments via DocumentFile
        var current = DocumentFile.fromTreeUri(context, treeUri) ?: return null
        val segments = clean.split('/').filter { it.isNotEmpty() }
        for (segment in segments) {
            current = current.findFile(segment) ?: return null
        }
        safUriCache[cacheKey] = current.uri
        return current.uri
    }

    private fun safUriExists(uri: Uri): Boolean {
        return runCatching {
            context.contentResolver.query(
                uri,
                arrayOf(DocumentsContract.Document.COLUMN_DOCUMENT_ID),
                null,
                null,
                null,
            )?.use { cursor -> cursor.moveToFirst() } ?: false
        }.getOrDefault(false)
    }

    private fun normalizeRelativePath(path: String): String {
        return path.replace('\\', '/').trimStart('/')
    }
}
