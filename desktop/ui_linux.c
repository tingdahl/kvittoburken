#if defined(__linux__)

#include <gtk/gtk.h>
#include <stdlib.h>
#include <string.h>

extern void goOnOpenBrowserClicked(void);
extern char *goOnMoveDatabase(const char *path, char **err_out);
extern char *goOnOpenDatabase(const char *path, char **err_out);

static GtkWidget *g_window = NULL;
static GtkWidget *g_path_label = NULL;
static GtkWidget *g_status_label = NULL;
static gchar *g_current_db_path = NULL;

static void add_db_filters(GtkFileChooser *chooser) {
    GtkFileFilter *db_filter = gtk_file_filter_new();
    gtk_file_filter_set_name(db_filter, "SQLite-databaser (*.db)");
    gtk_file_filter_add_pattern(db_filter, "*.db");
    gtk_file_chooser_add_filter(chooser, db_filter);

    GtkFileFilter *all_filter = gtk_file_filter_new();
    gtk_file_filter_set_name(all_filter, "Alla filer");
    gtk_file_filter_add_pattern(all_filter, "*");
    gtk_file_chooser_add_filter(chooser, all_filter);
}

static void show_error_dialog(GtkWindow *parent, const char *msg) {
    GtkWidget *dlg = gtk_message_dialog_new(
        parent,
        GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
        GTK_MESSAGE_ERROR,
        GTK_BUTTONS_OK,
        "%s",
        msg && msg[0] ? msg : "Ett okänt fel uppstod."
    );
    gtk_window_set_title(GTK_WINDOW(dlg), "Kvittoburken");
    gtk_dialog_run(GTK_DIALOG(dlg));
    gtk_widget_destroy(dlg);
}

static void update_displayed_path(const char *new_path, const char *status_msg) {
    if (new_path) {
        g_free(g_current_db_path);
        g_current_db_path = g_strdup(new_path);
        if (g_path_label) {
            gtk_label_set_text(GTK_LABEL(g_path_label), g_current_db_path);
            gtk_widget_set_tooltip_text(g_path_label, g_current_db_path);
        }
    }
    if (g_status_label) {
        gtk_label_set_text(GTK_LABEL(g_status_label), status_msg ? status_msg : "");
    }
}

static void on_open_clicked(GtkButton *button, gpointer user_data) {
    (void)button;
    (void)user_data;
    goOnOpenBrowserClicked();
}

static void on_move_clicked(GtkButton *button, gpointer user_data) {
    (void)button;
    (void)user_data;

    GtkFileChooserNative *native = gtk_file_chooser_native_new(
        "Flytta eller byt namn på databas",
        g_window ? GTK_WINDOW(g_window) : NULL,
        GTK_FILE_CHOOSER_ACTION_SAVE,
        "Flytta",
        "Avbryt"
    );
    GtkFileChooser *chooser = GTK_FILE_CHOOSER(native);
    gtk_file_chooser_set_do_overwrite_confirmation(chooser, TRUE);
    add_db_filters(chooser);

    if (g_current_db_path && g_current_db_path[0]) {
        gchar *dir = g_path_get_dirname(g_current_db_path);
        gchar *base = g_path_get_basename(g_current_db_path);
        gtk_file_chooser_set_current_folder(chooser, dir);
        gtk_file_chooser_set_current_name(chooser, base);
        g_free(dir);
        g_free(base);
    }

    if (gtk_native_dialog_run(GTK_NATIVE_DIALOG(native)) == GTK_RESPONSE_ACCEPT) {
        char *chosen = gtk_file_chooser_get_filename(chooser);
        if (chosen) {
            char *err_msg = NULL;
            char *updated = goOnMoveDatabase(chosen, &err_msg);
            if (updated) {
                update_displayed_path(updated, "Databasen flyttad. Ladda om fliken i webbläsaren vid behov.");
                free(updated);
            } else {
                show_error_dialog(g_window ? GTK_WINDOW(g_window) : NULL, err_msg ? err_msg : "Kunde inte flytta databasen.");
                free(err_msg);
            }
            g_free(chosen);
        }
    }

    g_object_unref(native);
}

static void on_switch_clicked(GtkButton *button, gpointer user_data) {
    (void)button;
    (void)user_data;

    GtkFileChooserNative *native = gtk_file_chooser_native_new(
        "Öppna befintlig databas",
        g_window ? GTK_WINDOW(g_window) : NULL,
        GTK_FILE_CHOOSER_ACTION_OPEN,
        "Öppna",
        "Avbryt"
    );
    GtkFileChooser *chooser = GTK_FILE_CHOOSER(native);
    add_db_filters(chooser);

    if (g_current_db_path && g_current_db_path[0]) {
        gchar *dir = g_path_get_dirname(g_current_db_path);
        gtk_file_chooser_set_current_folder(chooser, dir);
        g_free(dir);
    }

    if (gtk_native_dialog_run(GTK_NATIVE_DIALOG(native)) == GTK_RESPONSE_ACCEPT) {
        char *chosen = gtk_file_chooser_get_filename(chooser);
        if (chosen) {
            char *err_msg = NULL;
            char *updated = goOnOpenDatabase(chosen, &err_msg);
            if (updated) {
                update_displayed_path(updated, "Databasen bytt. Ladda om fliken i webbläsaren vid behov.");
                free(updated);
            } else {
                show_error_dialog(g_window ? GTK_WINDOW(g_window) : NULL, err_msg ? err_msg : "Kunde inte öppna vald databas.");
                free(err_msg);
            }
            g_free(chosen);
        }
    }

    g_object_unref(native);
}

static void on_quit_clicked(GtkButton *button, gpointer user_data) {
    (void)button;
    (void)user_data;
    gtk_main_quit();
}

static void on_window_destroy(GtkWidget *widget, gpointer user_data) {
    (void)widget;
    (void)user_data;
    gtk_main_quit();
}

static gboolean idle_quit_cb(gpointer data) {
    (void)data;
    if (gtk_main_level() > 0) {
        gtk_main_quit();
    }
    return G_SOURCE_REMOVE;
}

void request_gtk_quit(void) {
    g_idle_add(idle_quit_cb, NULL);
}

void show_gtk_error(const char *msg) {
    int argc = 0;
    char **argv = NULL;
    if (!gtk_init_check(&argc, &argv)) {
        return;
    }
    show_error_dialog(NULL, msg);
}

int prompt_gtk_missing_db(const char *missing_path, const char *default_path, char **chosen_path_out) {
    int argc = 0;
    char **argv = NULL;
    if (!gtk_init_check(&argc, &argv)) {
        return -1;
    }

    if (chosen_path_out) {
        *chosen_path_out = NULL;
    }

    for (;;) {
        GtkWidget *dlg = gtk_message_dialog_new(
            NULL,
            GTK_DIALOG_MODAL,
            GTK_MESSAGE_WARNING,
            GTK_BUTTONS_NONE,
            "Databasfilen kunde inte hittas:\n%s\n\nVill du leta upp den flyttade filen eller skapa en ny databas på standardplatsen?\n(%s)",
            missing_path ? missing_path : "",
            default_path ? default_path : ""
        );
        gtk_window_set_title(GTK_WINDOW(dlg), "Kvittoburken – Databas saknas");
        gtk_dialog_add_button(GTK_DIALOG(dlg), "Avsluta", GTK_RESPONSE_CANCEL);
        gtk_dialog_add_button(GTK_DIALOG(dlg), "Skapa ny", 2);
        gtk_dialog_add_button(GTK_DIALOG(dlg), "Välj befintlig…", 1);
        gtk_dialog_set_default_response(GTK_DIALOG(dlg), 1);

        gint resp = gtk_dialog_run(GTK_DIALOG(dlg));
        gtk_widget_destroy(dlg);
        while (gtk_events_pending()) {
            gtk_main_iteration();
        }

        if (resp == 2) {
            return 2;
        }
        if (resp != 1) {
            return 0;
        }

        GtkFileChooserNative *native = gtk_file_chooser_native_new(
            "Välj befintlig databas",
            NULL,
            GTK_FILE_CHOOSER_ACTION_OPEN,
            "Öppna",
            "Avbryt"
        );
        add_db_filters(GTK_FILE_CHOOSER(native));
        if (missing_path && missing_path[0]) {
            gchar *dir = g_path_get_dirname(missing_path);
            if (g_file_test(dir, G_FILE_TEST_IS_DIR)) {
                gtk_file_chooser_set_current_folder(GTK_FILE_CHOOSER(native), dir);
            }
            g_free(dir);
        }

        gint file_resp = gtk_native_dialog_run(GTK_NATIVE_DIALOG(native));
        char *chosen = NULL;
        if (file_resp == GTK_RESPONSE_ACCEPT) {
            chosen = gtk_file_chooser_get_filename(GTK_FILE_CHOOSER(native));
        }
        g_object_unref(native);
        while (gtk_events_pending()) {
            gtk_main_iteration();
        }

        if (chosen) {
            if (chosen_path_out) {
                *chosen_path_out = strdup(chosen);
            }
            g_free(chosen);
            return 1;
        }
    }
}

int run_gtk_launcher(
    const char *title,
    const char *heading,
    const char *db_path,
    const char *open_label,
    const char *move_label,
    const char *switch_label,
    const char *quit_label
) {
    int argc = 0;
    char **argv = NULL;
    if (!gtk_init_check(&argc, &argv)) {
        return 0;
    }

    g_free(g_current_db_path);
    g_current_db_path = g_strdup(db_path ? db_path : "");

    g_window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(g_window), title);
    gtk_window_set_default_size(GTK_WINDOW(g_window), 460, 220);
    gtk_window_set_resizable(GTK_WINDOW(g_window), FALSE);
    gtk_window_set_position(GTK_WINDOW(g_window), GTK_WIN_POS_CENTER);
    gtk_container_set_border_width(GTK_CONTAINER(g_window), 18);
    g_signal_connect(g_window, "destroy", G_CALLBACK(on_window_destroy), NULL);

    GtkWidget *vbox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    gtk_container_add(GTK_CONTAINER(g_window), vbox);

    GtkWidget *heading_label = gtk_label_new(NULL);
    gchar *markup = g_markup_printf_escaped("<b>%s</b>", heading);
    gtk_label_set_markup(GTK_LABEL(heading_label), markup);
    g_free(markup);
    gtk_widget_set_halign(heading_label, GTK_ALIGN_START);
    gtk_box_pack_start(GTK_BOX(vbox), heading_label, FALSE, FALSE, 0);

    g_path_label = gtk_label_new(g_current_db_path);
    gtk_label_set_ellipsize(GTK_LABEL(g_path_label), PANGO_ELLIPSIZE_MIDDLE);
    gtk_label_set_selectable(GTK_LABEL(g_path_label), TRUE);
    gtk_widget_set_tooltip_text(g_path_label, g_current_db_path);
    gtk_widget_set_halign(g_path_label, GTK_ALIGN_START);
    gtk_style_context_add_class(gtk_widget_get_style_context(g_path_label), "dim-label");
    gtk_box_pack_start(GTK_BOX(vbox), g_path_label, FALSE, FALSE, 0);

    GtkWidget *db_btn_box = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    gtk_widget_set_halign(db_btn_box, GTK_ALIGN_START);
    gtk_box_pack_start(GTK_BOX(vbox), db_btn_box, FALSE, FALSE, 2);

    GtkWidget *move_btn = gtk_button_new_with_label(move_label ? move_label : "Flytta…");
    g_signal_connect(move_btn, "clicked", G_CALLBACK(on_move_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(db_btn_box), move_btn, FALSE, FALSE, 0);

    GtkWidget *switch_btn = gtk_button_new_with_label(switch_label ? switch_label : "Öppna annan…");
    g_signal_connect(switch_btn, "clicked", G_CALLBACK(on_switch_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(db_btn_box), switch_btn, FALSE, FALSE, 0);

    g_status_label = gtk_label_new("");
    gtk_widget_set_halign(g_status_label, GTK_ALIGN_START);
    gtk_style_context_add_class(gtk_widget_get_style_context(g_status_label), "dim-label");
    gtk_box_pack_start(GTK_BOX(vbox), g_status_label, FALSE, FALSE, 0);

    GtkWidget *spacer = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
    gtk_box_pack_start(GTK_BOX(vbox), spacer, TRUE, TRUE, 0);

    GtkWidget *btn_box = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
    gtk_widget_set_halign(btn_box, GTK_ALIGN_END);
    gtk_box_pack_start(GTK_BOX(vbox), btn_box, FALSE, FALSE, 0);

    GtkWidget *quit_btn = gtk_button_new_with_label(quit_label);
    g_signal_connect(quit_btn, "clicked", G_CALLBACK(on_quit_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(btn_box), quit_btn, FALSE, FALSE, 0);

    GtkWidget *open_btn = gtk_button_new_with_label(open_label);
    gtk_style_context_add_class(gtk_widget_get_style_context(open_btn), "suggested-action");
    gtk_widget_set_can_default(open_btn, TRUE);
    g_signal_connect(open_btn, "clicked", G_CALLBACK(on_open_clicked), NULL);
    gtk_box_pack_start(GTK_BOX(btn_box), open_btn, FALSE, FALSE, 0);
    gtk_widget_grab_default(open_btn);

    gtk_widget_show_all(g_window);
    gtk_main();

    g_window = NULL;
    g_path_label = NULL;
    g_status_label = NULL;
    g_free(g_current_db_path);
    g_current_db_path = NULL;
    return 1;
}

#endif
