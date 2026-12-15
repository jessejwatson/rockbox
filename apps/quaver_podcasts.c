/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Library → Podcasts (B1-T43).
 *
 * The card (contract with the companion, B1-T40):
 *   /Podcasts/<Show>/<YYYY-MM-DD> <Title>.<ext>, /Podcasts/<Show>/cover.jpg
 *   /.quaver/podcasts.state, written only here: UTF-8, one line per
 *   episode, "<path>\t<position_ms>\t<length_ms>\t<played 0|1>", the path
 *   from the card root ("/Podcasts/<Show>/<file>"); "#" lines are comments.
 *   Written to a temp file and renamed over it. Lines for files that are
 *   gone are dropped at boot and after USB. An episode without a line is
 *   new.
 *
 * An episode plays on its own (a one-track playlist) from its saved
 * position. Its position is saved when its track finishes in any way (stop,
 * skip, the end, power off: PLAYBACK_EVENT_TRACK_FINISH, in the audio
 * thread, as stock's playback log), when it pauses and every 30 s while it
 * plays (the UI thread's action update). Within 30 s of its end, or at its
 * end, it is played (and its position goes back to 0).
 *
 * Memory: nothing is allocated (an allocation while music plays shrinks
 * the audio buffer, which restarts playback, B1-T31): the lists and the
 * state's cache are static.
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
#include <ctype.h>
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "dir.h"
#include "crc32.h"
#include "action.h"
#include "audio.h"
#include "appevents.h"
#include "playback.h"
#include "playlist.h"
#include "settings.h"
#include "splash.h"
#include "misc.h"
#include "filetypes.h"
#include "root_menu.h"
#include "gui/list.h"
#include "quaver.h"

#define PODCAST_DIR     "/Podcasts"
#define STATE_FILE      "/.quaver/podcasts.state"
#define STATE_TMP       "/.quaver/podcasts.state.tmp"
#define NEAR_END_MS     30000       /* played within 30 s of the end */
#define SAVE_EVERY      (30 * HZ)   /* while playing */

/* --- the state file ---------------------------------------------------- */

/* The state, cached by path checksum: read once, kept in step with every
 * write. A checksum, not the path: 12 bytes an episode. */
#define STATE_MAX 1024
struct pc_state {
    uint32_t crc;
    int32_t pos;        /* ms */
    int32_t len;        /* ms, 0 if not known yet */
    bool played;
};
static struct pc_state cache[STATE_MAX];
static int cache_count;
static bool cache_loaded;
static struct mutex state_mtx;  /* the audio thread writes too */
static char line[MAX_PATH + 64];

static uint32_t path_crc(const char *path)
{
    return crc_32(path, strlen(path), 0xffffffff);
}

/* "<path>\t<pos>\t<len>\t<played>": the path, or NULL */
static char *parse_line(char *s, long *pos, long *len, bool *played)
{
    char *f[4];
    int n = 0;

    if (*s == '#' || !*s)
        return NULL;
    f[n++] = s;
    while (*s && n < 4)
    {
        if (*s == '\t')
        {
            *s = '\0';
            f[n++] = s + 1;
        }
        s++;
    }
    if (n < 4 || *f[0] != '/')
        return NULL;
    *pos = strtol(f[1], NULL, 10);
    *len = strtol(f[2], NULL, 10);
    *played = *f[3] == '1';
    return f[0];
}

static struct pc_state *cache_find(uint32_t crc)
{
    for (int i = 0; i < cache_count; i++)
        if (cache[i].crc == crc)
            return &cache[i];
    return NULL;
}

static void cache_put(uint32_t crc, long pos, long len, bool played)
{
    struct pc_state *st = cache_find(crc);
    if (!st)
    {
        if (cache_count >= STATE_MAX)
            return;
        st = &cache[cache_count++];
        st->crc = crc;
    }
    st->pos = pos;
    st->len = len;
    st->played = played;
}

/* the state file's lines, or the temp file's if a rename didn't happen */
static int state_open(void)
{
    int fd = open(STATE_FILE, O_RDONLY);
    if (fd < 0)
        fd = open(STATE_TMP, O_RDONLY);
    return fd;
}

static void cache_load(void)
{
    long pos, len;
    bool played;
    char *path;

    if (cache_loaded)
        return;
    cache_count = 0;
    cache_loaded = true;
    int fd = state_open();
    if (fd < 0)
        return;
    while (read_line(fd, line, sizeof(line)) > 0)
        if ((path = parse_line(line, &pos, &len, &played)))
            cache_put(path_crc(path), pos, len, played);
    close(fd);
}

/* Rewrites the file through the temp file: each old line goes through
 * keep() (false drops it), then the new line if path is given */
static bool state_rewrite(bool (*keep)(const char *path), const char *path,
                          long pos, long len, bool played)
{
    long p, l;
    bool pl, changed = path != NULL;
    char *lpath;

    int out = open(STATE_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (out < 0)
    {
        mkdir("/.quaver");
        out = open(STATE_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
        if (out < 0)
            return false;
    }
    fdprintf(out, "# Quaver podcasts: path\tposition_ms\tlength_ms\tplayed\n");
    int in = open(STATE_FILE, O_RDONLY);
    if (in >= 0)
    {
        while (read_line(in, line, sizeof(line)) > 0)
        {
            if (!(lpath = parse_line(line, &p, &l, &pl)))
                continue;   /* comments: the header is written again */
            if ((path && !strcmp(lpath, path)) || (keep && !keep(lpath)))
            {
                changed = true;
                continue;
            }
            fdprintf(out, "%s\t%ld\t%ld\t%d\n", lpath, p, l, pl ? 1 : 0);
        }
        close(in);
    }
    if (path)
        fdprintf(out, "%s\t%ld\t%ld\t%d\n", path, pos, len, played ? 1 : 0);
    close(out);
    if (!changed)
    {
        remove(STATE_TMP);
        return true;
    }
    return rename(STATE_TMP, STATE_FILE) == 0;
}

static void state_set(const char *path, long pos, long len, bool played)
{
    mutex_lock(&state_mtx);
    cache_load();
    state_rewrite(NULL, path, pos, len, played);
    cache_put(path_crc(path), pos, len, played);
    mutex_unlock(&state_mtx);
}

static bool state_get(const char *path, struct pc_state *out)
{
    mutex_lock(&state_mtx);
    cache_load();
    struct pc_state *st = cache_find(path_crc(path));
    if (st)
        *out = *st;
    mutex_unlock(&state_mtx);
    return st != NULL;
}

static bool file_kept(const char *path)
{
    return file_exists(path);
}

void quaver_podcasts_prune(void)
{
    mutex_lock(&state_mtx);
    if (file_exists(STATE_FILE) || file_exists(STATE_TMP))
    {
        /* a temp file left by a power cut becomes the state */
        if (!file_exists(STATE_FILE))
            rename(STATE_TMP, STATE_FILE);
        state_rewrite(file_kept, NULL, 0, 0, false);
    }
    cache_loaded = false;   /* read again: the card may have changed */
    mutex_unlock(&state_mtx);
}

/* --- tracking the episode that plays ----------------------------------- */

static bool is_episode(const char *path)
{
    return path && !strncmp(path, PODCAST_DIR "/", sizeof(PODCAST_DIR));
}

static void save_position(const struct mp3entry *id3, bool ended)
{
    long pos = id3->elapsed, len = id3->length;
    bool played = ended || (len > 0 && pos + NEAR_END_MS >= len);
    state_set(id3->path, played ? 0 : pos, len, played);
}

/* set by the UI thread before it stops an episode's repeat: that stop
 * isn't a position to save */
static volatile bool skip_next_finish;
static volatile bool episode_done;  /* an episode played to (near) its end */

/* audio thread: stop, skip, the end, power off */
static void episode_track_finish(unsigned short id, void *data)
{
    (void)id;
    struct track_event *ev = data;
    if (!ev->id3 || !is_episode(ev->id3->path) || (ev->flags & TEF_REWIND))
        return;
    if (skip_next_finish)
    {
        skip_next_finish = false;
        return;
    }
    long pos = ev->id3->elapsed, len = ev->id3->length;
    bool done = (ev->flags & TEF_AUTO_SKIP) || (len > 0 && pos + NEAR_END_MS >= len);
    save_position(ev->id3, done);
    if (done)
        episode_done = true;
}

/* UI thread, at each action update. The episode that is current: */
static char cur_path[MAX_PATH];
static bool cur_alone;      /* ... is the only track */
static long cur_since;

void quaver_podcasts_tick(void)
{
    static long next_save;
    static bool was_playing;
    struct pc_state st;

    int status = audio_status();
    const struct mp3entry *id3 = status ? audio_current_track() : NULL;
    if (!id3 || !is_episode(id3->path))
    {
        cur_path[0] = '\0';
        was_playing = false;
        episode_done = false;
        return;
    }

    if (strcmp(id3->path, cur_path))
    {
        /* An episode starts. Started elsewhere (the resume at power on,
         * Files), it goes on from its own position: stock's resume point
         * can be older than the last save here */
        strmemccpy(cur_path, id3->path, sizeof(cur_path));
        cur_alone = playlist_amount() == 1;
        cur_since = current_tick;
        next_save = current_tick + SAVE_EVERY;
        episode_done = false;
        if (state_get(id3->path, &st) && !st.played &&
            st.pos > (long)id3->elapsed + 2000)
            audio_ff_rewind(st.pos);
        return;
    }

    /* Repeat One / All plays a one-track playlist again: an episode plays
     * once */
    if (episode_done)
    {
        episode_done = false;
        if (cur_alone && playlist_amount() == 1)
        {
            skip_next_finish = true;
            audio_stop();
            return;
        }
    }

    /* Music started over an episode that plays alone: with stock's "Keep
     * current track when replacing playlist" (on by default) the episode
     * stays and the music is put after it. The music was asked for: on to
     * it (the episode's position is saved as it finishes). */
    if (cur_alone && playlist_amount() > 1 &&
        TIME_AFTER(current_tick, cur_since + 2 * HZ))
    {
        cur_alone = false;
        audio_next();
        return;
    }
    if (playlist_amount() == 1)
        cur_alone = true;

    /* every 30 s while it plays, and as it pauses */
    bool playing = !(status & AUDIO_STATUS_PAUSE);
    bool paused_now = was_playing && !playing;
    was_playing = playing;
    if (!paused_now && !(playing && TIME_AFTER(current_tick, next_save)))
        return;
    if (id3->elapsed > 0)
    {
        save_position(id3, false);
        next_save = current_tick + SAVE_EVERY;
    }
}

void quaver_podcasts_init(void)
{
    mutex_init(&state_mtx);
    add_event(PLAYBACK_EVENT_TRACK_FINISH, episode_track_finish);
    quaver_podcasts_prune();
}

/* --- the lists ---------------------------------------------------------- */

/* Names, kept in one static pool: the shows, then a show's episodes */
#define POOL_SIZE   (24 * 1024)
#define MAX_SHOWS   128
#define MAX_EPS     512
static char pool[POOL_SIZE];
static size_t pool_used;
static uint16_t shows[MAX_SHOWS], show_unplayed[MAX_SHOWS];
static int show_count;
static uint16_t eps[MAX_EPS];
static int ep_count;
static const char *cur_show;    /* the show whose episodes are listed */

static int pool_add(const char *s)
{
    size_t n = strlen(s) + 1;
    if (pool_used + n > POOL_SIZE)
        return -1;
    memcpy(pool + pool_used, s, n);
    pool_used += n;
    return pool_used - n;
}

static int cmp_show(const void *a, const void *b)
{
    return strcasecmp(pool + *(const uint16_t *)a, pool + *(const uint16_t *)b);
}

static int cmp_ep_newest(const void *a, const void *b)
{
    return strcmp(pool + *(const uint16_t *)b, pool + *(const uint16_t *)a);
}

static bool is_audio(const char *name)
{
    return (filetype_get_attr(name) & FILE_ATTR_MASK) == FILE_ATTR_AUDIO;
}

static void ep_path(char *buf, size_t size, const char *show, const char *file)
{
    snprintf(buf, size, PODCAST_DIR "/%s/%s", show, file);
}

/* a show's unplayed episodes (new or in progress) */
static int count_unplayed(const char *show)
{
    char dir[MAX_PATH], path[MAX_PATH];
    struct pc_state st;
    int n = 0;

    snprintf(dir, sizeof(dir), PODCAST_DIR "/%s", show);
    DIR *d = opendir(dir);
    if (!d)
        return 0;
    struct dirent *e;
    while ((e = readdir(d)))
    {
        if (e->d_name[0] == '.' || (dir_get_info(d, e).attribute & ATTR_DIRECTORY)
            || !is_audio(e->d_name))
            continue;
        ep_path(path, sizeof(path), show, e->d_name);
        if (!state_get(path, &st) || !st.played)
            n++;
    }
    closedir(d);
    return n;
}

static void load_shows(void)
{
    pool_used = 0;
    show_count = 0;
    DIR *d = opendir(PODCAST_DIR);
    if (!d)
        return;
    struct dirent *e;
    while ((e = readdir(d)) && show_count < MAX_SHOWS)
    {
        if (e->d_name[0] == '.' || !(dir_get_info(d, e).attribute & ATTR_DIRECTORY))
            continue;
        int off = pool_add(e->d_name);
        if (off < 0)
            break;
        shows[show_count++] = off;
    }
    closedir(d);
    qsort(shows, show_count, sizeof(shows[0]), cmp_show);
    for (int i = 0; i < show_count; i++)
        show_unplayed[i] = count_unplayed(pool + shows[i]);
}

/* after the shows in the pool */
static void load_episodes(const char *show, size_t base)
{
    char dir[MAX_PATH];

    pool_used = base;
    ep_count = 0;
    snprintf(dir, sizeof(dir), PODCAST_DIR "/%s", show);
    DIR *d = opendir(dir);
    if (!d)
        return;
    struct dirent *e;
    while ((e = readdir(d)) && ep_count < MAX_EPS)
    {
        if (e->d_name[0] == '.' || (dir_get_info(d, e).attribute & ATTR_DIRECTORY)
            || !is_audio(e->d_name))
            continue;
        int off = pool_add(e->d_name);
        if (off < 0)
            break;
        eps[ep_count++] = off;
    }
    closedir(d);
    qsort(eps, ep_count, sizeof(eps[0]), cmp_ep_newest);
}

/* "2026-03-01 Title.mp3": the date's length (10), or 0 */
static int date_len(const char *f)
{
    static const char pat[] = "dddd-dd-dd";
    for (int i = 0; i < 10; i++)
        if (pat[i] == 'd' ? !isdigit((unsigned char)f[i]) : f[i] != pat[i])
            return 0;
    return 10;
}

/* the title: no date, no extension */
static const char *ep_title(const char *file, char *buf, size_t size)
{
    int d = date_len(file);
    const char *s = file + d;
    while (d && *s == ' ')
        s++;
    if (!*s)            /* only a date: keep it */
        s = file;
    strmemccpy(buf, s, size);
    char *dot = strrchr(buf, '.');
    if (dot && dot != buf)
        *dot = '\0';
    return buf;
}

/* "2026-03-01 · 23 min left" / "· New" / "· Played" (%Qd) */
static const char *ep_detail(int i, char *buf, size_t size)
{
    char path[MAX_PATH];
    struct pc_state st;
    const char *file = pool + eps[i];
    int d = date_len(file);

    ep_path(path, sizeof(path), cur_show, file);
    bool known = state_get(path, &st);
    char mark[24];
    if (known && st.played)
        strcpy(mark, "Played");
    else if (known && st.pos > 0)
    {
        if (st.len > st.pos)
            snprintf(mark, sizeof(mark), "%ld min left",
                     (long)((st.len - st.pos + 59999) / 60000));
        else
            strcpy(mark, "In progress");
    }
    else
        strcpy(mark, "New");
    if (d)
        snprintf(buf, size, "%.10s \xc2\xb7 %s", file, mark);
    else
        strmemccpy(buf, mark, size);
    return buf;
}

static bool ep_played(int i)
{
    char path[MAX_PATH];
    struct pc_state st;
    ep_path(path, sizeof(path), cur_show, pool + eps[i]);
    return state_get(path, &st) && st.played;
}

static const char *show_get_name(int i, void *data, char *buf, size_t size)
{
    (void)data; (void)buf; (void)size;
    return pool + shows[i];
}

static const char *ep_get_name(int i, void *data, char *buf, size_t size)
{
    (void)data;
    return ep_title(pool + eps[i], buf, size);
}

static enum themable_icons show_get_icon(int i, void *data)
{
    (void)i; (void)data;
    return Icon_Folder;
}

static enum themable_icons ep_get_icon(int i, void *data)
{
    (void)i; (void)data;
    return Icon_Audio;
}

/* %Qd / %Qg for the podcast lists (apps/gui/skin_engine/skin_tokens.c):
 * a row's detail line and whether it is played. NULL / false in any other
 * list. */
const char *quaver_podcasts_detail(const struct gui_synclist *l, int item,
                                   char *buf, size_t size)
{
    if (!l || item < 0 || item >= l->nb_items)
        return NULL;
    if (l->callback_get_item_name == ep_get_name)
        return ep_detail(item, buf, size);
    if (l->callback_get_item_name == show_get_name)
    {
        int n = show_unplayed[item];
        if (!n)
            return NULL;
        snprintf(buf, size, "%d new", n);
        return buf;
    }
    return NULL;
}

bool quaver_podcasts_played(const struct gui_synclist *l, int item)
{
    return l && item >= 0 && item < l->nb_items
        && l->callback_get_item_name == ep_get_name && ep_played(item);
}

/* OK on an episode: it plays alone, from where it was left */
static bool play_episode(const char *path)
{
    struct pc_state st;
    long start = 0;

    /* the episode that plays (or is paused): on with it, not restarted
     * from its last save */
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (id3 && !strcmp(id3->path, path) && playlist_amount() == 1)
    {
        if (audio_status() & AUDIO_STATUS_PAUSE)
            audio_resume();
        return true;
    }
    if (state_get(path, &st) && !st.played && st.pos > 0)
        start = st.pos;
    if (!warn_on_pl_erase())
        return false;
    if (playlist_create(NULL, NULL) < 0 ||
        playlist_insert_track(NULL, path, PLAYLIST_INSERT_LAST, false, true) < 0)
        return false;
    playlist_start(0, start, 0);
    return true;
}

/* hold OK on an episode: Mark as played / Mark as unplayed */
static int mark_choice;
static const char *mark_get_name(int i, void *data, char *buf, size_t size)
{
    (void)i; (void)data; (void)buf; (void)size;
    return mark_choice ? "Mark as played" : "Mark as unplayed";
}

static void mark_menu(int i, char *title)
{
    char path[MAX_PATH];
    struct pc_state st;
    struct simplelist_info info;

    ep_path(path, sizeof(path), cur_show, pool + eps[i]);
    bool known = state_get(path, &st);
    bool played = known && st.played;
    mark_choice = !played;
    simplelist_info_init(&info, title, 1, NULL);
    info.get_name = mark_get_name;
    simplelist_show_list(&info);
    if (info.selection == 0)
        state_set(path, 0, known ? st.len : 0, !played);
}

static int ep_action(int action, struct gui_synclist *l)
{
    static char title[MAX_PATH];
    if (action == ACTION_STD_CONTEXT)
    {
        int i = gui_synclist_get_sel_pos(l);
        if (i >= 0 && i < ep_count)
        {
            ep_title(pool + eps[i], title, sizeof(title));
            mark_menu(i, title);
        }
        return ACTION_REDRAW;
    }
    return action;
}

/* a list closed: where to (GO_TO_*), or 0 to go on */
static int list_exit(struct simplelist_info *info, bool usb)
{
    if (usb)
        return GO_TO_ROOT;
    if (quaver_home_take())             /* MENU, hold MENU */
        return GO_TO_ROOT;
    if (info->selection == -2)          /* hold BACK: Now Playing */
    {
        quaver_hold_back_take();
        return GO_TO_WPS;
    }
    return info->selection < 0 ? GO_TO_PREVIOUS : 0;
}

static int episodes_screen(int show)
{
    struct simplelist_info info;
    char path[MAX_PATH];
    size_t base = pool_used;
    int sel = 0;

    cur_show = pool + shows[show];
    load_episodes(cur_show, base);
    if (!ep_count)
    {
        splash(HZ * 2, "No episodes yet");
        pool_used = base;
        return GO_TO_PREVIOUS;
    }
    while (1)
    {
        simplelist_info_init(&info, (char *)cur_show, ep_count, NULL);
        info.get_name = ep_get_name;
        info.get_icon = ep_get_icon;
        info.action_callback = ep_action;
        info.selection = sel;
        bool usb = simplelist_show_list(&info);
        int to = list_exit(&info, usb);
        if (to)
        {
            pool_used = base;
            return to;
        }
        sel = info.selection;
        ep_path(path, sizeof(path), cur_show, pool + eps[sel]);
        if (play_episode(path))
        {
            pool_used = base;
            return GO_TO_WPS;
        }
    }
}

int quaver_podcasts_screen(void)
{
    struct simplelist_info info;
    int sel = 0;

    load_shows();
    if (!show_count)
    {
        splash(HZ * 2, "No podcasts \xe2\x80\x94 subscribe in the Quaver app");
        return GO_TO_PREVIOUS;
    }
    while (1)
    {
        simplelist_info_init(&info, "Podcasts", show_count, NULL);
        info.get_name = show_get_name;
        info.get_icon = show_get_icon;
        info.selection = sel;
        bool usb = simplelist_show_list(&info);
        int to = list_exit(&info, usb);
        if (to)
            return to;
        sel = info.selection;
        to = episodes_screen(sel);
        if (to != GO_TO_PREVIOUS)
            return to;
        /* back from the episodes: their marks may have changed */
        show_unplayed[sel] = count_unplayed(pool + shows[sel]);
    }
}
