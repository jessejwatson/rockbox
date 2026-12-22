/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Kids Mode's screens (KM-T02). The core, the files and the PIN
 * are apps/quaver_kids.c (KM-T01); this is what the child sees and the
 * parent's quick add:
 *
 *  - Music (Home's Music while Kids Mode is on): the allowed playlists,
 *    albums and artists that are on the card, in one list from A to Z. A
 *    playlist opens its songs (the playlist viewer, as Favourites); an
 *    artist their albums and an album its songs, in the database browser
 *    (apps/tagtree.c, quaver_tagtree_kids_open()), where BACK at the top
 *    comes back here.
 *  - The quick add: "Add to Kids Mode" / "Remove from Kids Mode" on a
 *    playlist's, an album's, an artist's and a show's hold-OK menu while
 *    Kids Mode is off (quaver_kids_edit(), which also writes
 *    kids-edits.txt for the companion).
 *
 * Memory: nothing is allocated (the lists are static), as elsewhere in
 * Quaver: an allocation while music plays shrinks the audio buffer.
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 *
 * This software is distributed on an "AS IS" basis, WITHOUT WARRANTY OF ANY
 * KIND, either express or implied.
 *
 ****************************************************************************/
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "action.h"
#include "splash.h"
#include "misc.h"
#include "root_menu.h"
#include "playlist_viewer.h"
#include "tagcache.h"
#include "gui/list.h"
#include "quaver.h"

#ifdef HAVE_TAGCACHE

/* --- Music ----------------------------------------------------------- */

#define KIDS_ROWS 256
struct kids_row {
    uint8_t kind;           /* enum quaver_kids_kind */
    uint16_t i;             /* its place in quaver_kids_item()'s list */
};
static struct kids_row rows[KIDS_ROWS];
static int row_count;
static bool present[KIDS_ROWS];   /* while the rows are built */

static void row_item(const struct kids_row *r, struct quaver_kids_item *it)
{
    if (!quaver_kids_item(r->kind, r->i, it))
    {
        it->name = "";
        it->artist = "";
    }
}

/* "/Playlists/Bedtime Songs.m3u8": "Bedtime Songs" */
static const char *playlist_title(const char *path, char *buf, size_t size)
{
    const char *base = strrchr(path, '/');
    strmemccpy(buf, base ? base + 1 : path, size);
    char *dot = strrchr(buf, '.');
    if (dot && dot != buf)
        *dot = '\0';
    return buf;
}

static const char *row_title(const struct kids_row *r, char *buf, size_t size)
{
    struct quaver_kids_item it;
    row_item(r, &it);
    if (r->kind == QUAVER_KIDS_PLAYLIST)
        return playlist_title(it.name, buf, size);
    return it.name;
}

static int cmp_rows(const void *a, const void *b)
{
    char ba[MAX_PATH], bb[MAX_PATH];
    return strcasecmp(row_title(a, ba, sizeof(ba)), row_title(b, bb, sizeof(bb)));
}

/* Marks the rows of a kind whose name is one of tag's values (one pass
 * over the database's list of them). False if the database refused. */
static bool mark_present(int kind, int tag)
{
    struct tagcache_search tcs;
    char buf[128];
    struct quaver_kids_item it;
    int left = 0;

    for (int r = 0; r < row_count; r++)
        left += rows[r].kind == kind && !present[r];
    if (!left)
        return true;
    if (!tagcache_search(&tcs, tag))
        return false;
    while (left && tagcache_get_next(&tcs, buf, sizeof(buf)))
    {
        for (int r = 0; r < row_count; r++)
        {
            if (rows[r].kind != kind || present[r])
                continue;
            row_item(&rows[r], &it);
            if (!strcasecmp(tcs.result, it.name))
            {
                present[r] = true;
                left--;
            }
        }
    }
    tagcache_search_finish(&tcs);
    return true;
}

/* The allowed playlists, albums and artists on the card, A to Z. An
 * album's artist is checked when it opens (one search for it). */
static void load_rows(void)
{
    static const int kinds[] = {
        QUAVER_KIDS_PLAYLIST, QUAVER_KIDS_ALBUM, QUAVER_KIDS_ARTIST
    };
    row_count = 0;
    for (unsigned k = 0; k < ARRAYLEN(kinds); k++)
    {
        int n = quaver_kids_count(kinds[k]);
        for (int i = 0; i < n && row_count < KIDS_ROWS; i++)
        {
            rows[row_count].kind = kinds[k];
            rows[row_count].i = i;
            present[row_count] = false;
            row_count++;
        }
    }

    struct quaver_kids_item it;
    for (int r = 0; r < row_count; r++)
    {
        if (rows[r].kind != QUAVER_KIDS_PLAYLIST)
            continue;
        row_item(&rows[r], &it);
        present[r] = file_exists(it.name);
    }
    bool db = tagcache_is_usable();
    if (db && tagcache_get_commit_step() > 0)
        db = quaver_db_wait();      /* a commit refuses every search */
    if (db)
    {
        mark_present(QUAVER_KIDS_ALBUM, tag_album);
        mark_present(QUAVER_KIDS_ARTIST, tag_albumartist);
    }

    int n = 0;
    for (int r = 0; r < row_count; r++)
        if (present[r])
            rows[n++] = rows[r];
    row_count = n;
    qsort(rows, row_count, sizeof(rows[0]), cmp_rows);
}

static const char *music_get_name(int i, void *data, char *buf, size_t size)
{
    (void)data;
    if (i < 0 || i >= row_count)
        return "";
    return row_title(&rows[i], buf, size);
}

static enum themable_icons music_get_icon(int i, void *data)
{
    (void)data;
    if (i < 0 || i >= row_count)
        return Icon_NOICON;
    switch (rows[i].kind)
    {
        case QUAVER_KIDS_PLAYLIST:
            return Icon_Playlist;
        case QUAVER_KIDS_ALBUM:
            return Icon_Audio;
        default:
            return Icon_Folder;
    }
}

/* %Qd: what the row is */
const char *quaver_kids_detail(const struct gui_synclist *l, int item,
                               char *buf, size_t size)
{
    if (!l || l->callback_get_item_name != music_get_name
        || item < 0 || item >= row_count)
        return NULL;
    struct quaver_kids_item it;
    switch (rows[item].kind)
    {
        case QUAVER_KIDS_PLAYLIST:
            return "Playlist";
        case QUAVER_KIDS_ALBUM:
            row_item(&rows[item], &it);
            if (!it.artist || !*it.artist)
                return "Album";
            snprintf(buf, size, "Album \xc2\xb7 %s", it.artist);
            return buf;
        default:
            return "Artist";
    }
}

int quaver_kids_music_rows(void)
{
    return quaver_kids_count(QUAVER_KIDS_PLAYLIST)
         + quaver_kids_count(QUAVER_KIDS_ALBUM)
         + quaver_kids_count(QUAVER_KIDS_ARTIST);
}

/* opens row r: GO_TO_WPS (it plays), GO_TO_ROOT (Home, USB), GO_TO_PREVIOUS
 * (back to the list) */
static int open_row(int r)
{
    struct quaver_kids_item it;
    row_item(&rows[r], &it);
    if (rows[r].kind == QUAVER_KIDS_PLAYLIST)
    {
        if (!file_exists(it.name))
        {
            splash(HZ * 2, "It's not on this player any more");
            return GO_TO_PREVIOUS;
        }
        switch (playlist_viewer_ex(it.name, NULL))
        {
            case PLAYLIST_VIEWER_OK:
                return GO_TO_WPS;
            case PLAYLIST_VIEWER_USB:
            case PLAYLIST_VIEWER_MAINMENU:
                return GO_TO_ROOT;
            default:
                return GO_TO_PREVIOUS;
        }
    }
    if (rows[r].kind == QUAVER_KIDS_ALBUM)
        return quaver_kids_browse(it.artist, it.name);
    return quaver_kids_browse(it.name, NULL);
}

/* the row the list was last left on, by kind and name: an edit or USB can
 * change the list */
static struct kids_row last_row;
static char last_name[MAX_PATH];

int quaver_kids_music_screen(void)
{
    struct simplelist_info info;
    struct quaver_kids_item it;
    int sel = 0;

    while (1)
    {
        load_rows();
        if (!row_count)
        {
            splash(HZ * 2, "Nothing here yet. Ask a grown-up.");
            return GO_TO_ROOT;
        }
        for (int r = 0; r < row_count; r++)
        {
            if (rows[r].kind != last_row.kind)
                continue;
            row_item(&rows[r], &it);
            if (!strcmp(it.name, last_name))
                sel = r;
        }
        simplelist_info_init(&info, QUAVER_MUSIC_NAME, row_count, NULL);
        info.get_name = music_get_name;
        info.get_icon = music_get_icon;
        info.selection = sel;
        bool usb = simplelist_show_list(&info);
        if (usb || quaver_home_take())
            return GO_TO_ROOT;
        if (info.selection == -2)       /* hold BACK: Now Playing */
        {
            quaver_hold_back_take();
            return GO_TO_WPS;
        }
        if (info.selection < 0)
            return GO_TO_ROOT;          /* BACK: Home */
        sel = info.selection;
        last_row = rows[sel];
        row_item(&rows[sel], &it);
        strmemccpy(last_name, it.name, sizeof(last_name));
        int to = open_row(sel);
        if (to != GO_TO_PREVIOUS)
            return to;
    }
}

/* --- the parent's quick add ------------------------------------------- */

/* the item a hold-OK menu is for */
static struct {
    int kind;               /* -1: none */
    char name[MAX_PATH];
    char artist[128];
} target = { .kind = -1 };

void quaver_kids_target_set(int kind, const char *name, const char *artist)
{
    target.kind = kind;
    strmemccpy(target.name, name ? name : "", sizeof(target.name));
    strmemccpy(target.artist, artist ? artist : "", sizeof(target.artist));
}

bool quaver_kids_target_valid(void)
{
    return target.kind >= 0 && target.name[0] && !quaver_kids_active();
}

static bool target_listed(void)
{
    /* SFS-T05: a sound is in while all sounds are; SM-T10: a mix too */
    if (target.kind == QUAVER_KIDS_SOUND)
        return quaver_kids_sound_allowed(target.name);
    if (target.kind == QUAVER_KIDS_MIX)
        return quaver_kids_mix_allowed(target.name);
    return quaver_kids_listed(target.kind, target.name,
                              target.kind == QUAVER_KIDS_ALBUM ? target.artist : NULL);
}

const char *quaver_kids_target_label(void)
{
    return target_listed() ? "Remove from Kids Mode" : "Add to Kids Mode";
}

/* SM-T10: one mix out while all are in: all out, each other saved mix in
 * by name */
static bool mixes_remove(const char *name)
{
    struct quaver_mix m;
    bool ok = quaver_kids_edit(false, QUAVER_KIDS_MIXES, "", NULL);
    for (int i = 0; ok && i < quaver_mixes_count(); i++)
        if (quaver_mixes_get(i, &m) && strcasecmp(m.name, name))
            ok = quaver_kids_edit(true, QUAVER_KIDS_MIX, m.name, NULL);
    return ok;
}

bool quaver_kids_target_toggle(void)
{
    bool add = !target_listed();
    bool ok;
    /* SFS-T05: one sound out while all are in: all out, the others in */
    if (!add && target.kind == QUAVER_KIDS_SOUND &&
        quaver_kids_count(QUAVER_KIDS_SOUNDS) > 0)
        ok = quaver_sounds_kids_remove(target.name);
    else if (!add && target.kind == QUAVER_KIDS_MIX &&
             quaver_kids_count(QUAVER_KIDS_MIXES) > 0)
        ok = mixes_remove(target.name);     /* SM-T10: the same */
    else
        ok = quaver_kids_edit(add, target.kind, target.name,
                              target.kind == QUAVER_KIDS_ALBUM ? target.artist : NULL);
    if (!ok)
    {
        splash(HZ * 2, "Couldn't change Kids Mode");
        return false;
    }
    splash(HZ, add ? "Added to Kids Mode" : "Removed from Kids Mode");
    return true;
}

static const char *menu_get_name(int i, void *data, char *buf, size_t size)
{
    (void)i; (void)data; (void)buf; (void)size;
    return quaver_kids_target_label();
}

/* A one-item hold-OK menu (a podcast show's): the add or the remove. The
 * result as the podcasts' episode menu has it: ACTION_REDRAW (back to the
 * list), ACTION_STD_CANCEL with Home asked for, ACTION_TREE_WPS. */
int quaver_kids_menu(const char *title)
{
    struct simplelist_info info;

    if (!quaver_kids_target_valid())
        return ACTION_REDRAW;
    simplelist_info_init(&info, (char *)title, 1, NULL);
    info.get_name = menu_get_name;
    if (simplelist_show_list(&info))
    {
        quaver_home_request();
        return ACTION_STD_CANCEL;
    }
    if (info.selection == -2)
    {
        quaver_hold_back_take();
        return ACTION_TREE_WPS;
    }
    if (info.selection < 0)
    {
        if (quaver_home_take())
        {
            quaver_home_request();
            return ACTION_STD_CANCEL;
        }
        return ACTION_REDRAW;
    }
    quaver_kids_target_toggle();
    return ACTION_REDRAW;
}

#endif /* HAVE_TAGCACHE */

int quaver_kids_home_state(void)
{
    if (!quaver_kids_active())
        return 0;
    for (int kind = 0; kind < QUAVER_KIDS_KINDS; kind++)
        if (quaver_kids_count(kind) > 0)
            return 1;
    return 2;
}
