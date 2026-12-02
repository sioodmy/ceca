package dev.ceca.player.ui.theme

import android.graphics.Matrix
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.asComposePath
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.graphics.shapes.CornerRounding
import androidx.graphics.shapes.Morph
import androidx.graphics.shapes.RoundedPolygon
import androidx.graphics.shapes.circle
import androidx.graphics.shapes.rectangle
import androidx.graphics.shapes.star
import androidx.graphics.shapes.toPath

/**
 * Material 3 Expressive procedural polygon morphs powered by `androidx.graphics.shapes`.
 */
object ExpressiveShapes {

    private val circlePolygon: RoundedPolygon = RoundedPolygon.circle(numVertices = 8).normalized()

    private val squirclePolygon: RoundedPolygon = RoundedPolygon.rectangle(
        width = 1f,
        height = 1f,
        rounding = CornerRounding(radius = 0.28f, smoothing = 0.85f),
    ).normalized()

    private val softCookiePolygon: RoundedPolygon = RoundedPolygon.star(
        numVerticesPerRadius = 8,
        radius = 1f,
        innerRadius = 0.88f,
        rounding = CornerRounding(radius = 0.24f, smoothing = 0.6f),
    ).normalized()

    val playPauseMorph: Morph = Morph(start = circlePolygon, end = squirclePolygon)
    val playingBadgeMorph: Morph = Morph(start = circlePolygon, end = softCookiePolygon)
}

/**
 * Compose [Shape] that renders any [Morph] at [progress] (`0f..1f`), scaled to fill bounds cleanly.
 */
class MorphPolygonShape(
    private val morph: Morph,
    private val progress: Float,
    private val rotationDegrees: Float = 0f,
) : Shape {
    private val matrix = Matrix()

    override fun createOutline(
        size: Size,
        layoutDirection: LayoutDirection,
        density: Density,
    ): Outline {
        val androidPath = morph.toPath(progress.coerceIn(0f, 1f))
        matrix.reset()
        if (rotationDegrees != 0f) {
            matrix.postRotate(rotationDegrees, 0.5f, 0.5f)
        }
        matrix.postScale(size.width, size.height)
        androidPath.transform(matrix)
        return Outline.Generic(androidPath.asComposePath())
    }
}

/**
 * Google Android 16 Material 3 Expressive segmented-list corner helper.
 * Outer edges of a list group are generously rounded (24dp), inner seams are crisp (6dp),
 * and an active/playing item morphs smoothly into a full 24dp pill-card.
 */
@Composable
fun rememberExpressiveListItemShape(
    index: Int,
    count: Int,
    isActive: Boolean,
    outerRadius: Dp = 24.dp,
    innerRadius: Dp = 6.dp,
): RoundedCornerShape {
    val isFirst = index == 0
    val isLast = index == count - 1

    val topTarget = if (isActive || isFirst) outerRadius else innerRadius
    val bottomTarget = if (isActive || isLast) outerRadius else innerRadius

    val topRadius by animateDpAsState(
        targetValue = topTarget,
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "segTop",
    )
    val bottomRadius by animateDpAsState(
        targetValue = bottomTarget,
        animationSpec = MaterialTheme.motionScheme.fastEffectsSpec(),
        label = "segBottom",
    )

    val safeTop = topRadius.coerceAtLeast(0.dp)
    val safeBottom = bottomRadius.coerceAtLeast(0.dp)

    return RoundedCornerShape(
        topStart = safeTop,
        topEnd = safeTop,
        bottomStart = safeBottom,
        bottomEnd = safeBottom,
    )
}
