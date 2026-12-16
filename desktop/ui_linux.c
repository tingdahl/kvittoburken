#if defined(__linux__)

#include <gtk/gtk.h>

extern void goOnOpenBrowserClicked(void);

static void on_open_clicked(GtkButton *button, gpointer user_data) {
    (void)button;
    (void)user_data;
    goOnOpenBrowserClicked();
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

int run_gtk_launcher(const char *title, const char *heading, const char *db_path, const char *open_label, const char *quit_label) {
    int argc = 0;
    char **argv = NULL;
    if (!gtk_init_check(&argc, &argv)) {
        return 0;
    }

    GtkWidget *window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(window), title);
    gtk_window_set_default_size(GTK_WINDOW(window), 420, 170);
    gtk_window_set_resizable(GTK_WINDOW(window), FALSE);
    gtk_window_set_position(GTK_WINDOW(window), GTK_WIN_POS_CENTER);
    gtk_container_set_border_width(GTK_CONTAINER(window), 18);
    g_signal_connect(window, "destroy", G_CALLBACK(on_window_destroy), NULL);

    GtkWidget *vbox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 10);
    gtk_container_add(GTK_CONTAINER(window), vbox);

    GtkWidget *heading_label = gtk_label_new(NULL);
    gchar *markup = g_markup_printf_escaped("<b>%s</b>", heading);
    gtk_label_set_markup(GTK_LABEL(heading_label), markup);
    g_free(markup);
    gtk_widget_set_halign(heading_label, GTK_ALIGN_START);
    gtk_box_pack_start(GTK_BOX(vbox), heading_label, FALSE, FALSE, 0);

    GtkWidget *path_label = gtk_label_new(db_path);
    gtk_label_set_ellipsize(GTK_LABEL(path_label), PANGO_ELLIPSIZE_MIDDLE);
    gtk_label_set_selectable(GTK_LABEL(path_label), TRUE);
    gtk_widget_set_tooltip_text(path_label, db_path);
    gtk_widget_set_halign(path_label, GTK_ALIGN_START);
    gtk_style_context_add_class(gtk_widget_get_style_context(path_label), "dim-label");
    gtk_box_pack_start(GTK_BOX(vbox), path_label, FALSE, FALSE, 0);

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

    gtk_widget_show_all(window);
    gtk_main();
    return 1;
}

#endif
