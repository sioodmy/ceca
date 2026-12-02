#define _GNU_SOURCE
#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <gio/gio.h>
#include <gtk/gtk.h>
#include <netinet/in.h>
#include <signal.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <unistd.h>
#include <webkit/webkit.h>

#define APP_ID "dev.ceca.player"
#define DEFAULT_WIDTH 1060
#define DEFAULT_HEIGHT 740

typedef struct {
    GtkApplication *app;
    GtkWindow *window;
    WebKitWebView *webview;
    char *base_url;
    char *library_override;
    char *dev_url;
} CecaAppState;

typedef struct {
    WebKitWebView *webview;
    int req_id;
    bool multi;
} DialogContext;

/* --- Path & JSON Helpers --- */

static char *runtime_dir(void) {
    const char *xdg = g_getenv("XDG_RUNTIME_DIR");
    if (xdg && xdg[0] != '\0') {
        return g_build_filename(xdg, "ceca", NULL);
    }
    return g_strdup_printf("/tmp/ceca-%d", (int)getuid());
}

static char *state_dir(void) {
    const char *xdg = g_getenv("XDG_STATE_HOME");
    if (xdg && xdg[0] != '\0') {
        return g_build_filename(xdg, "ceca", NULL);
    }
    return g_build_filename(g_get_home_dir(), ".local", "state", "ceca", NULL);
}

static char *escape_json_string(const char *s) {
    if (!s) return g_strdup("null");
    GString *out = g_string_new("\"");
    for (const unsigned char *p = (const unsigned char *)s; *p; p++) {
        switch (*p) {
            case '"':  g_string_append(out, "\\\""); break;
            case '\\': g_string_append(out, "\\\\"); break;
            case '\b': g_string_append(out, "\\b"); break;
            case '\f': g_string_append(out, "\\f"); break;
            case '\n': g_string_append(out, "\\n"); break;
            case '\r': g_string_append(out, "\\r"); break;
            case '\t': g_string_append(out, "\\t"); break;
            default:
                if (*p < 0x20) {
                    g_string_append_printf(out, "\\u%04x", *p);
                } else {
                    g_string_append_c(out, (char)*p);
                }
        }
    }
    g_string_append_c(out, '"');
    return g_string_free(out, FALSE);
}

/* Simple JSON string/int field extractors for daemon.json & JS bridge payloads */
static char *json_extract_string(const char *json, const char *key) {
    char *needle = g_strdup_printf("\"%s\"", key);
    const char *pos = strstr(json, needle);
    g_free(needle);
    if (!pos) return NULL;
    pos = strchr(pos + strlen(key) + 2, ':');
    if (!pos) return NULL;
    pos++;
    while (*pos == ' ' || *pos == '\t' || *pos == '\n' || *pos == '\r') pos++;
    if (*pos != '"') return NULL;
    pos++;
    GString *val = g_string_new("");
    while (*pos && *pos != '"') {
        if (*pos == '\\' && *(pos + 1)) {
            pos++;
        }
        g_string_append_c(val, *pos);
        pos++;
    }
    return g_string_free(val, FALSE);
}

static int json_extract_int(const char *json, const char *key, int fallback) {
    char *needle = g_strdup_printf("\"%s\"", key);
    const char *pos = strstr(json, needle);
    g_free(needle);
    if (!pos) return fallback;
    pos = strchr(pos + strlen(key) + 2, ':');
    if (!pos) return fallback;
    pos++;
    while (*pos == ' ' || *pos == '\t') pos++;
    char *endptr = NULL;
    long v = strtol(pos, &endptr, 10);
    if (endptr == pos) return fallback;
    return (int)v;
}

static bool json_extract_bool(const char *json, const char *key, bool fallback) {
    char *needle = g_strdup_printf("\"%s\"", key);
    const char *pos = strstr(json, needle);
    g_free(needle);
    if (!pos) return fallback;
    pos = strchr(pos + strlen(key) + 2, ':');
    if (!pos) return fallback;
    pos++;
    while (*pos == ' ' || *pos == '\t') pos++;
    if (strncmp(pos, "true", 4) == 0) return true;
    if (strncmp(pos, "false", 5) == 0) return false;
    return fallback;
}

/* --- Daemon Discovery & Auto-Launch --- */

static bool check_tcp_loopback(int port) {
    if (port <= 0 || port > 65535) return false;
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return false;

    struct timeval tv = { .tv_sec = 0, .tv_usec = 250000 };
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((uint16_t)port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);

    int ok = (connect(fd, (struct sockaddr *)&addr, sizeof(addr)) == 0);
    close(fd);
    return ok;
}

static char *probe_running_daemon(void) {
    char *rdir = runtime_dir();
    char *info_path = g_build_filename(rdir, "daemon.json", NULL);
    g_free(rdir);

    char *contents = NULL;
    gsize len = 0;
    if (!g_file_get_contents(info_path, &contents, &len, NULL)) {
        g_free(info_path);
        return NULL;
    }
    g_free(info_path);

    int pid = json_extract_int(contents, "pid", 0);
    int port = json_extract_int(contents, "port", 0);
    char *base_url = json_extract_string(contents, "base_url");
    g_free(contents);

    if (pid > 0 && kill((pid_t)pid, 0) == 0 && check_tcp_loopback(port)) {
        if (base_url && base_url[0] != '\0') {
            return base_url;
        }
        g_free(base_url);
        return g_strdup_printf("http://127.0.0.1:%d", port);
    }

    g_free(base_url);
    return NULL;
}

static char *find_cecad_binary(const char *argv0) {
    const char *env_bin = g_getenv("CECA_DAEMON_BIN");
    if (env_bin && access(env_bin, X_OK) == 0) {
        return g_strdup(env_bin);
    }

    // Check alongside current executable (e.g. /nix/store/.../bin/cecad or ./build/cecad)
    char exe_buf[4096];
    ssize_t n = readlink("/proc/self/exe", exe_buf, sizeof(exe_buf) - 1);
    if (n > 0) {
        exe_buf[n] = '\0';
        char *dir = g_path_get_dirname(exe_buf);
        char *sibling = g_build_filename(dir, "cecad", NULL);
        g_free(dir);
        if (access(sibling, X_OK) == 0) {
            return sibling;
        }
        g_free(sibling);
    }

    if (argv0) {
        char *dir = g_path_get_dirname(argv0);
        char *sibling = g_build_filename(dir, "cecad", NULL);
        g_free(dir);
        if (access(sibling, X_OK) == 0) {
            return sibling;
        }
        g_free(sibling);
    }

    char *in_path = g_find_program_in_path("cecad");
    if (in_path) return in_path;

    return g_strdup("cecad");
}

static char *ensure_daemon_running(const char *argv0, const char *library_override) {
    char *existing = probe_running_daemon();
    if (existing) return existing;

    char *cecad_bin = find_cecad_binary(argv0);
    char *sdir = state_dir();
    g_mkdir_with_parents(sdir, 0755);
    char *log_path = g_build_filename(sdir, "cecad.log", NULL);
    g_free(sdir);

    pid_t pid = fork();
    if (pid == 0) {
        // Fully detach into its own session so closing the desktop window NEVER kills cecad!
        setsid();
        signal(SIGHUP, SIG_IGN);

        int devnull = open("/dev/null", O_RDONLY);
        if (devnull >= 0) {
            dup2(devnull, STDIN_FILENO);
            close(devnull);
        }
        int logfd = open(log_path, O_CREAT | O_WRONLY | O_APPEND, 0644);
        if (logfd >= 0) {
            dup2(logfd, STDOUT_FILENO);
            dup2(logfd, STDERR_FILENO);
            close(logfd);
        }

        if (library_override && library_override[0] != '\0') {
            execlp(cecad_bin, cecad_bin, "--library", library_override, (char *)NULL);
        } else {
            execlp(cecad_bin, cecad_bin, (char *)NULL);
        }
        _exit(127);
    }

    g_free(cecad_bin);
    g_free(log_path);

    // Poll up to 6 seconds for daemon readiness
    for (int i = 0; i < 120; i++) {
        g_usleep(50000);
        char *url = probe_running_daemon();
        if (url) return url;
    }

    return NULL;
}

/* --- Window Size Persistence --- */

static void load_window_size(int *w, int *h) {
    *w = DEFAULT_WIDTH;
    *h = DEFAULT_HEIGHT;
    char *sdir = state_dir();
    char *path = g_build_filename(sdir, "window.size", NULL);
    g_free(sdir);

    char *txt = NULL;
    if (g_file_get_contents(path, &txt, NULL, NULL)) {
        int rw = 0, rh = 0;
        if (sscanf(txt, "%d %d", &rw, &rh) == 2 && rw >= 480 && rh >= 400 && rw <= 4096 && rh <= 2560) {
            *w = rw;
            *h = rh;
        }
        g_free(txt);
    }
    g_free(path);
}

static void save_window_size(GtkWindow *win) {
    int w = gtk_widget_get_width(GTK_WIDGET(win));
    int h = gtk_widget_get_height(GTK_WIDGET(win));
    if (w < 480 || h < 400) return;

    char *sdir = state_dir();
    g_mkdir_with_parents(sdir, 0755);
    char *path = g_build_filename(sdir, "window.size", NULL);
    g_free(sdir);

    char *buf = g_strdup_printf("%d %d\n", w, h);
    g_file_set_contents(path, buf, -1, NULL);
    g_free(buf);
    g_free(path);
}

/* --- JS <-> Native GTK4 Bridge --- */

static void resolve_js_request(WebKitWebView *wv, int req_id, const char *json_value) {
    char *js = g_strdup_printf("window.__cecaResolve && window.__cecaResolve(%d, %s);", req_id, json_value);
    webkit_web_view_evaluate_javascript(wv, js, -1, NULL, NULL, NULL, NULL, NULL);
    g_free(js);
}

static void on_folder_picked(GObject *source, GAsyncResult *res, gpointer user_data) {
    DialogContext *ctx = (DialogContext *)user_data;
    GFile *file = gtk_file_dialog_select_folder_finish(GTK_FILE_DIALOG(source), res, NULL);
    if (file) {
        char *path = g_file_get_path(file);
        char *escaped = escape_json_string(path);
        resolve_js_request(ctx->webview, ctx->req_id, escaped);
        g_free(escaped);
        g_free(path);
        g_object_unref(file);
    } else {
        resolve_js_request(ctx->webview, ctx->req_id, "null");
    }
    g_object_unref(ctx->webview);
    g_free(ctx);
}

static void on_files_picked(GObject *source, GAsyncResult *res, gpointer user_data) {
    DialogContext *ctx = (DialogContext *)user_data;
    GString *arr = g_string_new("[");
    bool first = true;

    if (ctx->multi) {
        GListModel *files = gtk_file_dialog_open_multiple_finish(GTK_FILE_DIALOG(source), res, NULL);
        if (files) {
            guint count = g_list_model_get_n_items(files);
            for (guint i = 0; i < count; i++) {
                GFile *f = G_FILE(g_list_model_get_item(files, i));
                if (f) {
                    char *path = g_file_get_path(f);
                    if (path) {
                        if (!first) g_string_append_c(arr, ',');
                        char *esc = escape_json_string(path);
                        g_string_append(arr, esc);
                        g_free(esc);
                        g_free(path);
                        first = false;
                    }
                    g_object_unref(f);
                }
            }
            g_object_unref(files);
        }
    } else {
        GFile *f = gtk_file_dialog_open_finish(GTK_FILE_DIALOG(source), res, NULL);
        if (f) {
            char *path = g_file_get_path(f);
            if (path) {
                char *esc = escape_json_string(path);
                g_string_append(arr, esc);
                g_free(esc);
                g_free(path);
            }
            g_object_unref(f);
        }
    }

    g_string_append_c(arr, ']');
    resolve_js_request(ctx->webview, ctx->req_id, arr->str);
    g_string_free(arr, TRUE);
    g_object_unref(ctx->webview);
    g_free(ctx);
}

static void apply_window_theme(CecaAppState *state, bool dark) {
    GtkSettings *settings = gtk_settings_get_default();
    if (settings) {
        g_object_set(settings, "gtk-application-prefer-dark-theme", dark ? TRUE : FALSE, NULL);
    }
    if (state->webview) {
        GdkRGBA bg = dark
            ? (GdkRGBA){ 16.0f / 255.0f, 15.0f / 255.0f, 20.0f / 255.0f, 1.0f }
            : (GdkRGBA){ 252.0f / 255.0f, 249.0f / 255.0f, 254.0f / 255.0f, 1.0f };
        webkit_web_view_set_background_color(state->webview, &bg);
    }
}

static void on_script_message(WebKitUserContentManager *ucm, JSCValue *value, gpointer user_data) {
    (void)ucm;
    CecaAppState *state = (CecaAppState *)user_data;
    if (!jsc_value_is_string(value)) return;
    char *raw = jsc_value_to_string(value);
    if (!raw) return;

    char *action = json_extract_string(raw, "action");
    int req_id = json_extract_int(raw, "id", 0);

    if (action && strcmp(action, "pickFolder") == 0) {
        GtkFileDialog *dlg = gtk_file_dialog_new();
        gtk_file_dialog_set_title(dlg, "Wybierz folder");
        DialogContext *ctx = g_new0(DialogContext, 1);
        ctx->webview = g_object_ref(state->webview);
        ctx->req_id = req_id;
        gtk_file_dialog_select_folder(dlg, state->window, NULL, on_folder_picked, ctx);
        g_object_unref(dlg);
    } else if (action && strcmp(action, "pickFiles") == 0) {
        char *mode = json_extract_string(raw, "mode");
        GtkFileDialog *dlg = gtk_file_dialog_new();
        GListStore *filters = g_list_store_new(GTK_TYPE_FILE_FILTER);

        GtkFileFilter *filter = gtk_file_filter_new();
        bool multi = true;
        if (mode && strcmp(mode, "image") == 0) {
            multi = false;
            gtk_file_dialog_set_title(dlg, "Wybierz okładkę albumu");
            gtk_file_filter_set_name(filter, "Obrazy (JPG, PNG, WebP)");
            gtk_file_filter_add_pattern(filter, "*.jpg");
            gtk_file_filter_add_pattern(filter, "*.jpeg");
            gtk_file_filter_add_pattern(filter, "*.png");
            gtk_file_filter_add_pattern(filter, "*.webp");
        } else if (mode && strcmp(mode, "torrent") == 0) {
            gtk_file_dialog_set_title(dlg, "Wybierz pliki .torrent");
            gtk_file_filter_set_name(filter, "Pliki Torrent (*.torrent)");
            gtk_file_filter_add_pattern(filter, "*.torrent");
        } else {
            gtk_file_dialog_set_title(dlg, "Wybierz pliki muzyczne, ZIP lub .torrent");
            gtk_file_filter_set_name(filter, "Audio, ZIP, Torrent");
            const char *pats[] = {
                "*.flac", "*.mp3", "*.opus", "*.ogg", "*.m4a", "*.wav",
                "*.aac", "*.wma", "*.aiff", "*.alac", "*.wv", "*.ape",
                "*.zip", "*.torrent", NULL
            };
            for (int i = 0; pats[i]; i++) {
                gtk_file_filter_add_pattern(filter, pats[i]);
            }
        }
        g_list_store_append(filters, filter);
        g_object_unref(filter);

        GtkFileFilter *all_filter = gtk_file_filter_new();
        gtk_file_filter_set_name(all_filter, "Wszystkie pliki");
        gtk_file_filter_add_pattern(all_filter, "*");
        g_list_store_append(filters, all_filter);
        g_object_unref(all_filter);

        gtk_file_dialog_set_filters(dlg, G_LIST_MODEL(filters));
        g_object_unref(filters);
        g_free(mode);

        DialogContext *ctx = g_new0(DialogContext, 1);
        ctx->webview = g_object_ref(state->webview);
        ctx->req_id = req_id;
        ctx->multi = multi;

        if (multi) {
            gtk_file_dialog_open_multiple(dlg, state->window, NULL, on_files_picked, ctx);
        } else {
            gtk_file_dialog_open(dlg, state->window, NULL, on_files_picked, ctx);
        }
        g_object_unref(dlg);
    } else if (action && strcmp(action, "setWindowTheme") == 0) {
        bool dark = json_extract_bool(raw, "dark", true);
        apply_window_theme(state, dark);
    } else if (action && strcmp(action, "closeWindow") == 0) {
        if (state->window) {
            gtk_window_close(state->window);
        }
    }

    g_free(action);
    g_free(raw);
}

/* Native GTK4 File & Folder Drag-and-Drop -> passes exact OS paths directly to JS -> cecad! */
static gboolean on_native_drop(GtkDropTarget *target, const GValue *value, double x, double y, gpointer user_data) {
    (void)target;
    (void)x;
    (void)y;
    CecaAppState *state = (CecaAppState *)user_data;
    if (!G_VALUE_HOLDS(value, GDK_TYPE_FILE_LIST)) return FALSE;

    GdkFileList *list = g_value_get_boxed(value);
    if (!list) return FALSE;
    GSList *files = gdk_file_list_get_files(list);
    if (!files) return FALSE;

    GString *arr = g_string_new("[");
    bool first = true;
    for (GSList *l = files; l != NULL; l = l->next) {
        GFile *f = G_FILE(l->data);
        char *path = g_file_get_path(f);
        if (path) {
            if (!first) g_string_append_c(arr, ',');
            char *esc = escape_json_string(path);
            g_string_append(arr, esc);
            g_free(esc);
            g_free(path);
            first = false;
        }
    }
    g_string_append_c(arr, ']');
    g_slist_free(files);

    if (!first && state->webview) {
        char *js = g_strdup_printf("window.__cecaOnNativeDrop && window.__cecaOnNativeDrop(%s);", arr->str);
        webkit_web_view_evaluate_javascript(state->webview, js, -1, NULL, NULL, NULL, NULL, NULL);
        g_free(js);
    }
    g_string_free(arr, TRUE);
    return !first;
}

static gboolean on_close_request(GtkWindow *win, gpointer user_data) {
    (void)user_data;
    save_window_size(win);
    // Returning FALSE allows GTK4 to destroy the window & exit the client process cleanly,
    // while the detached cecad background daemon keeps playing music uninterrupted!
    return FALSE;
}

static const char *BRIDGE_SCRIPT =
    "(function() {\n"
    "  let nextId = 1;\n"
    "  const pending = new Map();\n"
    "  window.__cecaResolve = function(id, value) {\n"
    "    const fn = pending.get(id);\n"
    "    if (fn) { pending.delete(id); fn(value); }\n"
    "  };\n"
    "  function send(payload) {\n"
    "    window.webkit.messageHandlers.ceca.postMessage(JSON.stringify(payload));\n"
    "  }\n"
    "  window.cecaDesktop = {\n"
    "    isNative: true,\n"
    "    pickFolder: () => new Promise((resolve) => {\n"
    "      const id = nextId++; pending.set(id, resolve);\n"
    "      send({ action: 'pickFolder', id });\n"
    "    }),\n"
    "    pickFiles: (mode) => new Promise((resolve) => {\n"
    "      const id = nextId++; pending.set(id, resolve);\n"
    "      send({ action: 'pickFiles', mode: mode || 'audio', id });\n"
    "    }),\n"
    "    setWindowTheme: (dark) => send({ action: 'setWindowTheme', dark: !!dark }),\n"
    "    closeWindow: () => send({ action: 'closeWindow' })\n"
    "  };\n"
    "})();\n";

static void on_activate(GtkApplication *app, gpointer user_data) {
    CecaAppState *state = (CecaAppState *)user_data;
    if (state->window) {
        gtk_window_present(state->window);
        return;
    }

    int w = DEFAULT_WIDTH, h = DEFAULT_HEIGHT;
    load_window_size(&w, &h);

    GtkWidget *win = gtk_application_window_new(app);
    gtk_window_set_title(GTK_WINDOW(win), "Ceca");
    gtk_window_set_icon_name(GTK_WINDOW(win), APP_ID);
    gtk_window_set_default_size(GTK_WINDOW(win), w, h);
    gtk_widget_set_size_request(win, 460, 480);

    WebKitUserContentManager *ucm = webkit_user_content_manager_new();
    webkit_user_content_manager_register_script_message_handler(ucm, "ceca", NULL);
    g_signal_connect(ucm, "script-message-received::ceca", G_CALLBACK(on_script_message), state);

    WebKitUserScript *script = webkit_user_script_new(
        BRIDGE_SCRIPT,
        WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
        WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START,
        NULL,
        NULL
    );
    webkit_user_content_manager_add_script(ucm, script);
    webkit_user_script_unref(script);

    WebKitSettings *wk_settings = webkit_settings_new();
    webkit_settings_set_enable_smooth_scrolling(wk_settings, TRUE);
    webkit_settings_set_enable_developer_extras(wk_settings, g_getenv("CECA_DEVTOOLS") != NULL);

    GtkWidget *wv = g_object_new(
        WEBKIT_TYPE_WEB_VIEW,
        "user-content-manager", ucm,
        "settings", wk_settings,
        NULL
    );
    g_object_unref(ucm);
    g_object_unref(wk_settings);

    state->window = GTK_WINDOW(win);
    state->webview = WEBKIT_WEB_VIEW(wv);

    apply_window_theme(state, true);

    // Capture native OS file & folder drops anywhere on the window
    GtkDropTarget *drop = gtk_drop_target_new(GDK_TYPE_FILE_LIST, GDK_ACTION_COPY);
    gtk_event_controller_set_propagation_phase(GTK_EVENT_CONTROLLER(drop), GTK_PHASE_CAPTURE);
    g_signal_connect(drop, "drop", G_CALLBACK(on_native_drop), state);
    gtk_widget_add_controller(win, GTK_EVENT_CONTROLLER(drop));

    g_signal_connect(win, "close-request", G_CALLBACK(on_close_request), state);

    gtk_window_set_child(GTK_WINDOW(win), wv);

    const char *target_url = state->dev_url ? state->dev_url : state->base_url;
    webkit_web_view_load_uri(state->webview, target_url);

    gtk_window_present(GTK_WINDOW(win));
}

int main(int argc, char **argv) {
    // Forward daemon / remote control CLI subcommands straight to cecad
    if (argc > 1) {
        const char *sub = argv[1];
        if (strcmp(sub, "daemon") == 0) {
            char *cecad = find_cecad_binary(argv[0]);
            char **new_argv = g_new0(char *, argc + 1);
            new_argv[0] = cecad;
            new_argv[1] = "serve";
            for (int i = 2; i < argc; i++) new_argv[i] = argv[i];
            execvp(cecad, new_argv);
            perror("execvp cecad");
            return 1;
        }
        if (strcmp(sub, "play") == 0 || strcmp(sub, "pause") == 0 ||
            strcmp(sub, "toggle") == 0 || strcmp(sub, "next") == 0 ||
            strcmp(sub, "prev") == 0 || strcmp(sub, "stop") == 0 ||
            strcmp(sub, "status") == 0 || strcmp(sub, "quit") == 0) {
            char *cecad = find_cecad_binary(argv[0]);
            argv[0] = cecad;
            execvp(cecad, argv);
            perror("execvp cecad");
            return 1;
        }
    }

    CecaAppState state;
    memset(&state, 0, sizeof(state));

    for (int i = 1; i < argc; i++) {
        if ((strcmp(argv[i], "--library") == 0 || strcmp(argv[i], "-l") == 0) && i + 1 < argc) {
            state.library_override = argv[++i];
        } else if (strcmp(argv[i], "--dev-url") == 0 && i + 1 < argc) {
            state.dev_url = argv[++i];
        } else if (strcmp(argv[i], "--help") == 0 || strcmp(argv[i], "-h") == 0) {
            printf("Ceca — Music Player & Library Manager\n\n"
                   "Usage:\n"
                   "  ceca                         Open desktop app (auto-starts cecad in background)\n"
                   "  ceca --library <dir>         Open using specified library directory\n"
                   "  ceca daemon [--library dir]  Run cecad daemon in foreground\n"
                   "  ceca play|pause|toggle|next|prev|stop|status|quit\n");
            return 0;
        }
    }

    if (!state.dev_url) {
        state.base_url = ensure_daemon_running(argv[0], state.library_override);
        if (!state.base_url) {
            fprintf(stderr, "Failed to start or connect to cecad background daemon.\n");
            return 1;
        }
    }

    GtkApplication *app = gtk_application_new(APP_ID, G_APPLICATION_DEFAULT_FLAGS);
    state.app = app;
    g_signal_connect(app, "activate", G_CALLBACK(on_activate), &state);

    // Strip custom flags before handing to GtkApplication
    char *gtk_argv[] = { argv[0], NULL };
    int status = g_application_run(G_APPLICATION(app), 1, gtk_argv);

    g_object_unref(app);
    g_free(state.base_url);
    return status;
}
