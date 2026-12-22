/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the Pomodoro timer and its screen (PT-T01).
 *
 * The screen fills the space under the status bar in Line's colours and
 * accent (whatever the theme: Orbit is going), like the Sleep Timer's
 * picker: a ring of Line's broken line (24 arc dashes, PT-T03), filled
 * clockwise from 12 in the accent, empty ones in the divider colour, and
 * the time large in its middle with POMODORO under it.
 *
 * Set: the wheel and PREV/NEXT step the time by 5 min, 5 min to the
 * maximum (Settings > Behaviour > Pomodoro > Maximum, 2 h at first; PT-T06);
 * the ring shows its place in that range. It opens at the last time started
 * (quaver_pomodoro_mins, 25 min at first). OK starts it.
 * Running: the time left counts down and the ring empties. OK pauses and
 * resumes, hold OK asks to stop it, BACK leaves it running.
 *
 * The timer is current_tick's, kept in RAM, whether the screen is open or
 * not. Its end runs in quaver_pomodoro_tick() (each action update) on the
 * UI thread. With nothing pressed the UI thread may be blocked in
 * get_action() (Now Playing waits for a button), so a tick task posts an
 * empty event to the button queue once the time is up (and through the
 * fade): get_action() returns and the next one runs the update.
 *
 * The end (Settings > Behaviour > Pomodoro > End):
 * - the chime, a soft two-note bell made here (sines with a slow decay)
 *   on the mixer's beep channel, over the music or on its own;
 * - the fade: what plays (music, a podcast, a Sound) fades out over
 *   FADE_S seconds in the volume's dB steps and pauses; a second later
 *   the volume is as it was. As Sounds' sleep timer fade does
 *   (apps/quaver_sounds.c), the volume is held (quaver_volume_hold_by(),
 *   PT-T05: the Pomodoro's own hold) so the fade's volume isn't kept as
 *   the kind's. With the chime, it starts once the chime has rung, so the
 *   chime isn't faded too. Something else played in the fade (another
 *   kind), or a pause or stop, ends it with that kind's volume.
 * - PT-T05: what the fade paused, while it's still paused, is resumed by
 *   the next timer's start, fading in from silence to the volume over
 *   FADE_IN_S seconds. Played, stopped or changed meanwhile: not.
 * Whichever it is, the screen lights (quaver_screen_wake(), PT-T07), then
 * goes off at the backlight timeout; Screen off and lock stays locked.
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
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "action.h"
#include "button.h"
#include "lcd.h"
#include "backlight.h"     /* is_backlight_on(), PT-T16 */
#include "font.h"
#include "viewport.h"
#include "settings.h"
#include "lang.h"
#include "misc.h"
#include "audio.h"
#include "metadata.h"
#include "string-extra.h"
#include "sound.h"
#include "pcm_mixer.h"
#include "pcmbuf.h"
#include "fixedpoint.h"
#include "gui/yesno.h"
#include "statusbar-skinned.h"
#include "splash.h"
#include "quaver.h"
#include "bitmaps/quaver_usb_art.h"

#define MINS_MIN    5
#define MINS_STEP   5
/* the dial's last step: Settings > Behaviour > Pomodoro > Maximum (PT-T06) */
#define MINS_MAX    quaver_pomodoro_max_mins()
#define STEPS       ((MINS_MAX - MINS_MIN) / MINS_STEP + 1)    /* 30 at 2.5 h */

/* PT-T06: the dial's maximum, minutes: the setting, 30 min to 6 h */
int quaver_pomodoro_max_mins(void)
{
    return MAX(30, MIN(360, global_settings.quaver_pomodoro_max));
}

/* the setting's value: "2h 30min" */
const char *quaver_pomodoro_max_format(char *buf, size_t size, int mins,
                                       const char *unit)
{
    (void)unit;
    return quaver_sleep_format(buf, size, mins * 60, NULL);
}

/* the setting chosen: the time last started (where the dial opens) is no
 * more than it */
void quaver_pomodoro_max_changed(int mins)
{
    if (global_settings.quaver_pomodoro_mins > mins)
        global_settings.quaver_pomodoro_mins = mins;
}

/* --- the timer ---------------------------------------------------------- */

enum { POM_IDLE, POM_RUNNING, POM_PAUSED };
enum { END_NONE, END_CHIME, END_FADE, END_RESTORE, END_FADE_IN };

#define FADE_S      10
#define FADE_IN_S   5       /* PT-T05: a bit quicker than the fade out */
#define WAKE_EVERY  (HZ / 5)

static struct {
    volatile int state;
    long deadline;      /* running: when it ends */
    long left;          /* paused: ticks left */
    long total;         /* ticks it was started with */
    volatile int end;   /* END_*: the end in progress */
    long end_since;     /* when that part began */
    int fade_base, fade_set;
    int fade_kind;      /* QUAVER_SPEED_*: what's fading */
    /* PT-T05: what the fade paused (its file), while it may fade in */
    bool paused_by_fade;
    char paused_path[MAX_PATH];
    long next_wake;
    bool task;          /* the tick task is in */
    bool ducked;        /* PT-T12: what plays is under the chime */
    bool toast;         /* PT-T13: "Pomodoro done" to show */
    long toast_since;
} pt;

static long ticks_left(void)
{
    switch (pt.state)
    {
        case POM_RUNNING:
        {
            long left = pt.deadline - current_tick;
            return left > 0 ? left : 0;
        }
        case POM_PAUSED:
            return pt.left;
    }
    return 0;
}

bool quaver_pomodoro_running(void)
{
    return pt.state != POM_IDLE;
}

/* In the tick interrupt: wakes the UI thread (see the top) when there's
 * something for quaver_pomodoro_tick() to do */
static void wake_task(void)
{
    bool due = (pt.state == POM_RUNNING &&
                !TIME_BEFORE(current_tick, pt.deadline)) ||
               pt.end != END_NONE || pt.toast;
    if (due && !TIME_BEFORE(current_tick, pt.next_wake))
    {
        pt.next_wake = current_tick + WAKE_EVERY;
        button_queue_post(BUTTON_NONE, 0);
    }
}

static void fade_in_begin(void);

static void timer_start(int mins)
{
    pt.total = (long)mins * 60 * HZ;
    pt.deadline = current_tick + pt.total;
    pt.next_wake = current_tick;
    if (!pt.task)
    {
        tick_add_task(wake_task);
        pt.task = true;
    }
    pt.state = POM_RUNNING;
    fade_in_begin();    /* PT-T05 */
}

static void timer_pause(bool pause)
{
    if (pause && pt.state == POM_RUNNING)
    {
        pt.left = ticks_left();
        pt.state = POM_PAUSED;
    }
    else if (!pause && pt.state == POM_PAUSED)
    {
        pt.deadline = current_tick + pt.left;
        pt.state = POM_RUNNING;
    }
}

/* --- the chime ---------------------------------------------------------- */

/* Two notes, A5 then E5, each a sine with a quieter octave over it that
 * dies sooner; a 6 ms rise and an exponential fall. Made in the mixer's
 * callback, a block at a time (its interrupt: no division, a table). */
#define SINE_BITS   10
#define BLOCK       512                 /* frames */
#define CHIME_MS    3200
#define NOTE2_MS    450
#define ATTACK_MS   6

struct partial {
    unsigned freq;      /* Hz */
    int amp;            /* of 32767 */
    int decay;          /* env -= env >> decay, each frame */
    int start_ms;
};
static const struct partial partials[] = {
    { 880,  3700, 15, 0 },          /* A5 (PT-T12: 3 dB up) */
    { 1760, 1000, 12, 0 },
    { 659,  3700, 15, NOTE2_MS },   /* E5 */
    { 1318, 1000, 12, NOTE2_MS },
};
#define PARTIALS ARRAYLEN(partials)

static int16_t sine[1 << SINE_BITS];
static int16_t chime_buf[BLOCK * 2] __attribute__((aligned(4)));
static struct {
    uint32_t phase[PARTIALS], step[PARTIALS];
    int32_t env[PARTIALS];          /* Q30 */
    int start[PARTIALS];            /* frame it starts at */
    int attack;                     /* frames */
    int gain;                       /* Q8: louder over music (PT-T12) */
    int pos, len;                   /* frames */
} ch;

static void chime_rate(uint32_t fs)
{
    for (unsigned i = 0; i < PARTIALS; i++)
    {
        ch.step[i] = fp_div(partials[i].freq, fs, 32);
        ch.start[i] = fs / 1000 * partials[i].start_ms;
    }
    ch.attack = fs / 1000 * ATTACK_MS;
    ch.len = fs / 1000 * CHIME_MS;
}

static void chime_more(const void **start, size_t *size)
{
    int n = MIN(BLOCK, ch.len - ch.pos);

    if (n <= 0)
    {
        *start = NULL;
        *size = 0;
        return;
    }
    for (int f = 0; f < n; f++)
    {
        int pos = ch.pos + f;
        int32_t s = 0;
        for (unsigned i = 0; i < PARTIALS; i++)
        {
            int t = pos - ch.start[i];
            if (t < 0)
                continue;
            int32_t v = sine[ch.phase[i] >> (32 - SINE_BITS)] *
                        partials[i].amp >> 15;
            int32_t env = ch.env[i] >> 15;          /* Q15 */
            if (t < ch.attack)
                env = env * t / ch.attack;
            s += v * env >> 15;
            ch.phase[i] += ch.step[i];
            ch.env[i] -= ch.env[i] >> partials[i].decay;
        }
        s = s * ch.gain >> 8;
        chime_buf[2 * f] = chime_buf[2 * f + 1] = MAX(-32767, MIN(32767, s));
    }
    ch.pos += n;
    *start = chime_buf;
    *size = n * 2 * sizeof(int16_t);
}

static bool playing(void);

static void chime_play(void)
{
    static const struct mixer_play_cbs cbs = {
        .get_more = chime_more,
        .sampr_changed = chime_rate,
    };

    mixer_channel_stop(PCM_MIXER_CHAN_BEEP);
    if (!sine[1 << (SINE_BITS - 2)])            /* the table, once */
        for (int i = 0; i < 1 << SINE_BITS; i++)
            sine[i] = fp_sincos((unsigned long)i << (32 - SINE_BITS), NULL)
                      >> 16;
    chime_rate(mixer_get_frequency());
    for (unsigned i = 0; i < PARTIALS; i++)
    {
        ch.phase[i] = 0;
        ch.env[i] = 1 << 30;
    }
    ch.pos = 0;
    /* PT-T12: over music (mastered hot: about -9 dBFS RMS, so even ducked
     * 12 dB it buried the chime) 8 dB louder, peaks about -9 dBFS; on its
     * own as gentle as ever, about -17 */
    ch.gain = playing() ? 640 : 256;
    mixer_channel_set_amplitude(PCM_MIXER_CHAN_BEEP, MIX_AMP_UNITY);
    mixer_channel_play_data(PCM_MIXER_CHAN_BEEP, &cbs, NULL, 0);
}

/* --- the end ------------------------------------------------------------ */

static bool playing(void)
{
    int st = audio_status();
    return (st & AUDIO_STATUS_PLAY) && !(st & AUDIO_STATUS_PAUSE);
}

/* what plays (or is paused): its file, NULL if nothing */
static const char *track_path(void)
{
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    return id3 && id3->path[0] ? id3->path : NULL;
}

/* the kind of what plays, -1 if nothing */
static int track_kind(void)
{
    const char *path = track_path();
    return path ? quaver_speed_kind_of(path) : -1;
}

/* PT-T12: what plays ducked 12 dB under the chime, so it's heard over
 * music (it was under it: at the player, with music on, it went unheard).
 * Stock's soft mode (pcmbuf, as for seeking) lowers only the playback
 * channel, not the chime's, and lives with pcmbuf's own fades; a mix's
 * other layers (their own channel) by as much (SM-T01). Let go
 * after the chime (Chime only) or with the fade's hold (fade_done()). */
static void duck(bool on)
{
    if (on == pt.ducked)
        return;
    pt.ducked = on;
    pcmbuf_soft_mode(on);
    quaver_mix_duck(on);    /* SM-T01: a mix's other layers too */
}

/* the fade's hold let go: the kind's own volume back (quaver_volume.c),
 * whichever kind it is now */
static void fade_done(void)
{
    duck(false);
    quaver_volume_hold_by(QUAVER_VOLUME_BY_POMODORO, false);
    pt.end = END_NONE;
}

static void fade_begin(void)
{
    /* the fade's volume isn't the kind's */
    quaver_volume_hold_by(QUAVER_VOLUME_BY_POMODORO, true);
    pt.fade_base = pt.fade_set = global_status.volume;
    pt.fade_kind = track_kind();
    pt.end = END_FADE;
    pt.end_since = current_tick;
}

/* PT-T05: a new timer's start resumes what the last one's fade paused,
 * if it's still paused, fading in from silence to the volume */
static void fade_in_begin(void)
{
    const char *path = track_path();
    bool still = pt.paused_by_fade && path &&
                 (audio_status() & AUDIO_STATUS_PAUSE) &&
                 !strcmp(path, pt.paused_path);
    pt.paused_by_fade = false;
    if (!still)
        return;
    if (pt.end == END_RESTORE)  /* its second after the pause isn't up */
        fade_done();
    quaver_volume_hold_by(QUAVER_VOLUME_BY_POMODORO, true);
    pt.fade_base = global_status.volume;    /* the volume to come back to */
    pt.fade_kind = quaver_speed_kind_of(path);
    sound_set_volume(sound_min(SOUND_VOLUME));
    pt.fade_set = global_status.volume;
    audio_resume();
    pt.end = END_FADE_IN;
    pt.end_since = current_tick;
}

static void end_begin(void)
{
    int how = global_settings.quaver_pomodoro_end;

    pt.state = POM_IDLE;
    if (pt.end != END_NONE && pt.end != END_CHIME)
        fade_done();    /* the last end's hold, still on: let go first */
    duck(false);
    pt.end = END_NONE;
    quaver_screen_wake();       /* PT-T07: in every end mode */
    pt.toast = true;            /* PT-T13: once the rest has started */
    pt.toast_since = current_tick;
    if (how != QUAVER_POMODORO_END_FADE)
        chime_play();
    if (!playing())
        return;
    if (how == QUAVER_POMODORO_END_FADE)
        fade_begin();
    else
    {
        duck(true);             /* PT-T12: the chime over what plays */
        pt.end = END_CHIME;     /* then the fade, or back up, once it's rung */
        pt.end_since = current_tick;
    }
}

/* The fade's step: in the volume's dB steps from where it was to the
 * lowest over FADE_S seconds, then paused; the volume back a second later
 * (a pause fades out on its own: a louder volume would be heard in its
 * tail). Stopped, paused or something else (another kind) played
 * meanwhile: the fade's over, the volume back now. PT-T05: the fade in,
 * from the lowest to the volume over FADE_IN_S seconds; a volume button
 * in it ends it at the volume chosen. */
static void end_step(void)
{
    long since = current_tick - pt.end_since;
    int vmin = sound_min(SOUND_VOLUME);

    switch (pt.end)
    {
        case END_CHIME:
            if (!playing() || since >= CHIME_MS * HZ / 1000)
            {
                if (playing() && global_settings.quaver_pomodoro_end ==
                                 QUAVER_POMODORO_END_CHIME_FADE)
                    fade_begin();       /* from the ducked level */
                else
                {
                    duck(false);
                    pt.end = END_NONE;
                }
            }
            break;
        case END_FADE:
        {
            if (!playing() || track_kind() != pt.fade_kind)
            {
                fade_done();
                break;
            }
            if (global_status.volume != pt.fade_set)
            {
                /* the volume buttons in the fade move what it fades from */
                pt.fade_base = MAX(vmin,
                                   MIN(sound_max(SOUND_VOLUME),
                                       pt.fade_base + global_status.volume -
                                       pt.fade_set));
                quaver_volume_held_set(pt.fade_base);
            }
            if (since >= FADE_S * HZ)
            {
                const char *path = track_path();
                audio_pause();
                /* what may fade in at the next timer's start */
                pt.paused_by_fade = path != NULL;
                if (path)
                    strmemccpy(pt.paused_path, path, sizeof(pt.paused_path));
                pt.end = END_RESTORE;
                pt.end_since = current_tick;
                break;
            }
            int v = pt.fade_base + (vmin - pt.fade_base) * since / (FADE_S * HZ);
            if (v != pt.fade_set || global_status.volume != pt.fade_set)
            {
                sound_set_volume(v);
                pt.fade_set = global_status.volume;  /* as limited */
            }
            break;
        }
        case END_RESTORE:
            if (since >= HZ)
                fade_done();
            break;
        case END_FADE_IN:
        {
            if (!playing() || track_kind() != pt.fade_kind)
            {
                fade_done();    /* paused, stopped or changed: as it was */
                break;
            }
            if (global_status.volume != pt.fade_set)
            {
                /* a volume button: the volume chosen is the kind's */
                quaver_volume_held_set(global_status.volume);
                fade_done();
                break;
            }
            if (since >= FADE_IN_S * HZ)
            {
                fade_done();    /* the kind's volume: where it was */
                break;
            }
            int v = vmin + (pt.fade_base - vmin) * since / (FADE_IN_S * HZ);
            if (v != pt.fade_set)
            {
                sound_set_volume(v);
                pt.fade_set = global_status.volume;  /* as limited */
            }
            break;
        }
    }
}

/* PT-T05: what the fade paused stops being the fade's once it's played,
 * stopped or replaced */
static void paused_check(void)
{
    if (!pt.paused_by_fade)
        return;
    const char *path = track_path();
    if (!path || !(audio_status() & AUDIO_STATUS_PAUSE) ||
        strcmp(path, pt.paused_path))
        pt.paused_by_fade = false;
}

/* PT-T13: "Pomodoro done", Quaver's info toast from the bottom (B1-T79),
 * on whatever screen is open, the Pomodoro screen too (it shows nothing
 * else for the end: it's back at the time set). After the chime, the
 * duck and the fade have started, so they aren't held up; the toast takes
 * its time on this thread (keys pressed meanwhile wait in the queue);
 * Fade only's fade, which began with the end, has its clock moved on by
 * the toast's time, so it's smooth. From screen off the wake
 * may light the LCD a moment later: up to a second for it, then none. */
static void toast_step(void)
{
#if defined(HAVE_LCD_ENABLE) || defined(HAVE_LCD_SLEEP)
    if (!lcd_active())
    {
        if (TIME_AFTER(current_tick, pt.toast_since + HZ))
            pt.toast = false;
        return;
    }
#endif
    pt.toast = false;
    long t0 = current_tick;
    splashf(HZ * 2, "%s", str(LANG_QUAVER_POMODORO_DONE));
    /* Fade only: its fade began with the end, and no step ran while the
     * toast had the thread. Its clock starts again from here, so it goes
     * on smoothly from where it was instead of jumping 2 s ahead. */
    if (pt.end == END_FADE)
        pt.end_since += current_tick - t0;
}

void quaver_pomodoro_tick(void)
{
    paused_check();
    if (pt.state == POM_RUNNING && !TIME_BEFORE(current_tick, pt.deadline))
        end_begin();
    if (pt.end != END_NONE)
        end_step();
    if (pt.toast)
        toast_step();
}

/* --- the screen --------------------------------------------------------- */

/* The ring (PT-T03): Line's broken line bent into a circle. 24 dashes, each
 * an annular sector (true arcs, constant thickness, radial ends) with
 * Line's 2.5 px corners, equal angles, anti-aliased from its distance
 * field. 24 because a dash is then about 20 px long, twice its thickness:
 * it reads as a line broken up, not as a row of dots (30 or 36 made pills
 * hardly longer than wide), and 24 is a multiple of 4, so every point is
 * folded into one quadrant and the ring is the same left/right and
 * top/bottom to the pixel. */
#define DASHES      24
#define DASH_T      8       /* px thick: a touch under Line's 10 px segments */
#define DASH_GAP    6       /* px between dashes, on the centre line */
#define DASH_CORNER 640     /* 2.5 px, Q8 */
#define RING_MARGIN 3       /* px from the edges of the space it's in */
#define CX          (LCD_WIDTH / 2)

#define FONT_DIGITS_LINE  FONT_DIR "/64-Inter-SemiBold-Digits.fnt" /* Line .wps */
#define FONT_DIGITS_ORBIT FONT_DIR "/58-InterDisplay-Medium.fnt"   /* Orbit .wps */
#define FONT_MID_LINE     FONT_DIR "/29-Inter-Bold.fnt"            /* Line .sbs */
#define FONT_MID_ORBIT    FONT_DIR "/23-InterDisplay-SemiBold.fnt"
#define FONT_CAPS_LINE    FONT_DIR "/13-Inter-MediumCaps.fnt"      /* Line .sbs */
#define FONT_CAPS_ORBIT   FONT_DIR "/14-JetBrainsMono-Medium.fnt"

static struct {
    struct quaver_look l;
    unsigned empty;
    int big, mid, caps;     /* font ids, FONT_UI if not loaded */
    int top, cy;            /* the space under the status bar; its middle row */
    int32_t cx8, cy8, r8;   /* the ring's centre and radius, Q8 */
    int32_t ux[DASHES / 4], uy[DASHES / 4];  /* the dashes' middles, Q14 */
    int32_t sinb, cosb;     /* a dash's half angle, Q14 */
    int lit;                /* segments drawn lit, -1 none drawn */
    int tx, ty, tw, th;     /* where the time and caption were drawn */
    int ink;                /* the big digits' visible top, below the line box's */
    struct viewport vp;
} sc;

/* Line's accent whatever the theme: Orbit's own accent (only "original"
 * differs) taken back to Line's */
static void look(void)
{
    quaver_get_look(&sc.l);
    if (sc.l.style != QUAVER_THEME_LINE)
        for (int a = 0; a < QUAVER_USB_ACCENTS; a++)
            if (quaver_usb_accent[QUAVER_THEME_ORBIT][sc.l.dark][a][0] == sc.l.acc)
            {
                sc.l.acc = quaver_usb_accent[QUAVER_THEME_LINE][sc.l.dark][a][0];
                sc.l.ink = quaver_usb_accent[QUAVER_THEME_LINE][sc.l.dark][a][1];
                break;
            }
    sc.empty = QUAVER_LINE_DIVIDER(sc.l.dark);
}

static int font_or(const char *a, const char *b)
{
    int id = quaver_loaded_font(a);
    return id != FONT_UI ? id : quaver_loaded_font(b);
}

static int text_w(const char *s, int font)
{
    int w = 0;
    font_getstringsize(s, &w, NULL, font);
    return w;
}

static unsigned mix(unsigned a, unsigned b, int a255) /* a255/255 of a */
{
    int r = (RGB_UNPACK_RED(a) * a255 + RGB_UNPACK_RED(b) * (255 - a255)) / 255;
    int g = (RGB_UNPACK_GREEN(a) * a255 + RGB_UNPACK_GREEN(b) * (255 - a255)) / 255;
    int bl = (RGB_UNPACK_BLUE(a) * a255 + RGB_UNPACK_BLUE(b) * (255 - a255)) / 255;
    return LCD_RGBPACK(r, g, bl);
}

static uint32_t isqrt(uint32_t v)
{
    uint32_t r = 0, bit = 1u << 30;
    while (bit > v)
        bit >>= 2;
    while (bit)
    {
        if (v >= r + bit)
        {
            v -= r + bit;
            r = (r >> 1) + bit;
        }
        else
            r >>= 1;
        bit >>= 2;
    }
    return r;
}

/* The ring's geometry, once the space is known: the radius as big as the
 * space allows (room round the digits), the dashes of one quadrant */
static void ring_setup(int h)
{
    sc.cx8 = LCD_WIDTH * 128;                   /* between pixels 159, 160 */
    sc.cy8 = sc.top * 256 + h * 128;
    sc.r8 = h * 128 - (RING_MARGIN * 2 + DASH_T) * 128;
    for (int j = 0; j < DASHES / 4; j++)
    {
        long c, sn = fp_sincos((unsigned long)((uint64_t)(2 * j + 1) *
                                               0x80000000UL / DASHES), &c);
        sc.ux[j] = sn >> 17;                    /* Q31 to Q14 */
        sc.uy[j] = c >> 17;
    }
    /* half a slot less half the gap (radians to turns: / 2 pi) */
    unsigned long half = 0x80000000UL / DASHES -
        (unsigned long)((uint64_t)DASH_GAP * 256 * 0x80000000UL /
                        (2 * 314159 * (uint64_t)sc.r8 / 100000));
    long c, sn = fp_sincos(half, &c);
    sc.sinb = sn >> 17;
    sc.cosb = c >> 17;
}

/* A dash's signed distance (Q8 px) at X, Y (Q8, folded: both >= 0, Y up)
 * from the radius r: a rounded box in (distance across the ring, distance
 * past the radial end) */
static int32_t dash_dist(int j, int32_t X, int32_t Y, int32_t r)
{
    int32_t along = (X * sc.ux[j] + Y * sc.uy[j]) >> 14;
    int32_t perp = abs((X * sc.uy[j] - Y * sc.ux[j]) >> 14);
    int32_t dr = abs(r - sc.r8) - (DASH_T * 128 - DASH_CORNER);
    int32_t de = ((perp * sc.cosb - along * sc.sinb) >> 14) + DASH_CORNER;
    int32_t ox = MIN(MAX(dr, 0), 1024), oy = MIN(MAX(de, 0), 1024);
    return (int32_t)isqrt(ox * ox + oy * oy) + MIN(MAX(dr, de), 0)
           - DASH_CORNER;
}

/* the ring: n of DASHES lit, clockwise from 12. Every pixel near the ring
 * is set (the page where no dash is), so it redraws over itself. */
static void draw_ring(int n)
{
    int32_t rin = sc.r8 - DASH_T * 128 - 256, rout = sc.r8 + DASH_T * 128 + 256;
    int ext = rout / 256 + 1;
    int x0 = sc.cx8 / 256 - ext, y0 = sc.cy8 / 256 - ext;

    for (int y = MAX(y0, sc.top); y < MIN(y0 + 2 * ext + 1, LCD_HEIGHT); y++)
    {
        int32_t dy = sc.cy8 - (y * 256 + 128);      /* up */
        for (int x = MAX(x0, 0); x < MIN(x0 + 2 * ext + 1, LCD_WIDTH); x++)
        {
            int32_t dx = x * 256 + 128 - sc.cx8;
            int32_t X = abs(dx), Y = abs(dy);
            int32_t r = isqrt((uint32_t)(X * X) + (uint32_t)(Y * Y));
            if (r < rin || r > rout)
                continue;
            int32_t d = INT32_MAX;
            int jn = 0;
            for (int j = 0; j < DASHES / 4; j++)
            {
                int32_t dj = dash_dist(j, X, Y, r);
                if (dj < d)
                {
                    d = dj;
                    jn = j;
                }
            }
            /* the quadrant's dash back to its place, clockwise from 12 */
            int i = dx >= 0 ? (dy >= 0 ? jn : DASHES / 2 - 1 - jn)
                            : (dy >= 0 ? DASHES - 1 - jn : DASHES / 2 + jn);
            int a = MAX(0, MIN(255, 128 - d));      /* half a px each side */
            lcd_set_foreground(a ? mix(i < n ? sc.l.acc : sc.empty, sc.l.bg, a)
                                 : sc.l.bg);
            lcd_drawpixel(x, y);
        }
    }
    sc.lit = n;
}

/* text drawn at x on the baseline in font; returns its width */
static int put(const char *t, int x, int base, int font, bool draw)
{
    if (draw)
    {
        sc.vp.font = font;
        lcd_putsxy(x, base - font_get(font)->ascent, t);
    }
    return text_w(t, font);
}

/* The time, centred on the ring's middle: "25:00" in the big digits; from
 * an hour "1:30" in them and ":00", the seconds, in the smaller font on
 * the same baseline (h:mm:ss in the big ones is wider than the ring).
 * Returns its width. */
static int put_time(long secs, int base, bool draw)
{
    char hm[12], ss[8];
    int h = secs / 3600, m = secs / 60 % 60, s = secs % 60;

    if (!h)
    {
        snprintf(hm, sizeof(hm), "%d:%02d", m, s);
        int w = put(hm, 0, base, sc.big, false);
        return put(hm, CX - w / 2, base, sc.big, draw);
    }
    snprintf(hm, sizeof(hm), "%d:%02d", h, m);
    snprintf(ss, sizeof(ss), ":%02d", s);
    int w1 = put(hm, 0, base, sc.big, false);
    int w = w1 + 1 + put(ss, 0, base, sc.mid, false);
    put(hm, CX - w / 2, base, sc.big, draw);
    put(ss, CX - w / 2 + w1 + 1, base, sc.mid, draw);
    return w;
}

/* Rows from the top of a font's line box to the first one with ink in
 * "0", found by drawing it and reading it back (the screen isn't updated
 * until the first draw, which clears it) */
static int ink_top(int font)
{
    struct font *pf = font_get(font);
    int w = text_w("0", font), y0 = sc.top;
    lcd_set_foreground(sc.l.bg);
    lcd_fillrect(0, y0, w, pf->height);
    fb_data bg = *FBADDR(0, y0);
    lcd_set_drawmode(DRMODE_FG);
    lcd_set_foreground(sc.l.fg);
    sc.vp.font = font;
    lcd_putsxy(0, y0, "0");
    lcd_set_drawmode(DRMODE_SOLID);
    for (int y = 0; y < pf->ascent; y++)
        for (int x = 0; x < w; x++)
            if (*FBADDR(x, y0 + y) != bg)
                return y;
    return 0;
}

#define CAPTION_GAP 12  /* px from the digits' baseline to the caption's box */

/* the inside of the ring: the time and the caption, what was there before
 * cleared. They're centred as one on the ring's centre (PT-T03): from the
 * digits' visible top to the caption's baseline (capitals: its visible
 * bottom), not the fonts' line boxes. */
static void draw_centre(long secs, int caption, bool accent_caption)
{
    int asc = font_get(sc.big)->ascent;
    int h = asc - sc.ink;                       /* the digits' visible height */
    int cap_asc = font_get(sc.caps)->ascent;
    /* (ink top + caption baseline) / 2 = the centre, in half pixels */
    int base = (sc.cy8 * 2 / 256 + h - CAPTION_GAP - cap_asc + 1) / 2;
    int cap_y = base + CAPTION_GAP;

    lcd_set_foreground(sc.l.bg);
    if (sc.tw)
        lcd_fillrect(sc.tx, sc.ty, sc.tw, sc.th);

    lcd_set_drawmode(DRMODE_FG);
    lcd_set_foreground(sc.l.fg);
    int w = put_time(secs, base, true);

    const char *cap = str(caption);
    char upper[32];
    size_t n;
    for (n = 0; cap[n] && n < sizeof(upper) - 1; n++)
        upper[n] = (cap[n] >= 'a' && cap[n] <= 'z') ? cap[n] - 'a' + 'A'
                                                     : cap[n];
    upper[n] = '\0';
    lcd_set_foreground(accent_caption ? sc.l.acc : sc.l.muted);
    int cw = put(upper, CX - text_w(upper, sc.caps) / 2, cap_y + 
                 font_get(sc.caps)->ascent, sc.caps, true);
    lcd_set_drawmode(DRMODE_SOLID);

    /* what to clear next time */
    w = MAX(w, cw) + 4;
    sc.tx = CX - w / 2;
    sc.ty = base - asc;
    sc.tw = w;
    sc.th = cap_y + font_get(sc.caps)->height - sc.ty;
}

static int mins_idx(int mins)
{
    mins = MAX(MINS_MIN, MIN(MINS_MAX, mins));
    return (mins - MINS_MIN) / MINS_STEP;
}

/* dashes lit: setting, the time's place in 5 min..the maximum (at least one);
 * running, the part left, rounded up */
static int lit_for(int idx)
{
    if (pt.state == POM_IDLE)
        return ((idx + 1) * DASHES + STEPS / 2) / STEPS ?: 1;
    long left = ticks_left();
    return pt.total ? (int)(((int64_t)left * DASHES + pt.total - 1) / pt.total)
                    : 0;
}

static void draw(int idx, bool all)
{
    long secs;
    int caption = LANG_QUAVER_POMODORO;

    lcd_set_viewport(&sc.vp);
    if (all)
    {
        lcd_set_foreground(sc.l.bg);
        lcd_fillrect(0, sc.top, LCD_WIDTH, LCD_HEIGHT - sc.top);
        sc.lit = -1;
        sc.tw = 0;
    }
    int n = lit_for(idx);
    if (n != sc.lit)
        draw_ring(n);
    if (pt.state == POM_IDLE)
        secs = (long)(MINS_MIN + idx * MINS_STEP) * 60;
    else
        secs = (ticks_left() + HZ - 1) / HZ;    /* as a countdown reads */
    if (pt.state == POM_PAUSED)
        caption = LANG_QUAVER_POMODORO_PAUSED;
    draw_centre(secs, caption, pt.state == POM_PAUSED);
    /* PT-T09: a full draw pushes the header too. quaver_pomodoro_open()
     * drew it without the time (%QF is empty while this screen is open)
     * and a yes/no's undo draws it again, but only in the frame buffer:
     * turning the status bar off drops its "dirty" flag before the LCD is
     * updated, so the screen under it would keep its time there (left
     * paused or running, it showed on this screen until the next screen) */
    if (all)
        lcd_update();
    else
        lcd_update_rect(0, sc.top, LCD_WIDTH, LCD_HEIGHT - sc.top);
}

/* PT-T15: the status bar drawn into the frame buffer now, then off again
 * (it's off while this screen shows, and the next full draw pushes the
 * whole frame buffer, PT-T09). undo(true) alone only queues its redraw,
 * which is never done once it's off again. With quaver_pomodoro_open()'s
 * enable(true) under this screen's enable(false), the undo is "on"
 * whatever opened it. (Angela's diagnosis and fix, SFS-T12.) */
static void header_again(bool force)
{
    viewportmanager_theme_undo(SCREEN_MAIN, force);
    sb_skin_update(SCREEN_MAIN, true);
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
    lcd_set_viewport(&sc.vp);
}

/* PT-T16: Behaviour > Pomodoro > Keep screen on. While a timer runs
 * (not paused, not ended) and this screen is open, the backlight's own
 * timeout is restarted each second, so it never runs out; the user's
 * timeout itself is never changed, so there's nothing to put back: on
 * leaving, pausing or the end it just runs out from the last restart.
 * Through quaver_screen_wake() (apps/action.c), not backlight_on() alone:
 * it also tells the screen-off logic (quaver_screen_was_off()) the screen
 * is lit, else the next button, 5 s after the last, would be taken as a
 * wake and eaten. Only while the backlight is on: a screen turned off by
 * hand (the power button, UTL-T25, which keeps it off and locked) or
 * opened dark by the 30 s return stays off, and "Never" isn't overridden. */
static void keep_screen_on(void)
{
    static long last;
    if (!global_settings.quaver_pomodoro_keep_on || pt.state != POM_RUNNING
        || is_keys_locked()     /* screen off and lock: kept dark */
        || !is_backlight_on(true) || !TIME_AFTER(current_tick, last + HZ))
        return;
    last = current_tick;
    quaver_screen_wake();
}

void quaver_pomodoro_screen(void)
{
    struct viewport *last;
    int idx = mins_idx(global_settings.quaver_pomodoro_mins);
    bool done = false, redraw = true, all = true;
#if defined(HAVE_LCD_ENABLE) || defined(HAVE_LCD_SLEEP)
    bool lcd_was_on = lcd_active();
#endif
    long shown = -1;
    int shown_state = -1;

    look();
    {
        /* the screen under the status bar, before it goes off */
        struct viewport ui;
        viewport_set_defaults(&ui, SCREEN_MAIN);
        sc.top = ui.y;
    }
    sc.cy = sc.top + (LCD_HEIGHT - sc.top) / 2;
    ring_setup(LCD_HEIGHT - sc.top);
    sc.big = font_or(FONT_DIGITS_LINE, FONT_DIGITS_ORBIT);
    sc.mid = font_or(FONT_MID_LINE, FONT_MID_ORBIT);
    sc.caps = font_or(FONT_CAPS_LINE, FONT_CAPS_ORBIT);
    /* the skinned status bar off while it shows, as the Sleep Timer's
     * picker: its updates would draw over it */
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
    viewport_set_fullscreen(&sc.vp, SCREEN_MAIN);
    sc.vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
    last = lcd_set_viewport(&sc.vp);
    sc.ink = ink_top(sc.big);

    while (!done)
    {
#if defined(HAVE_LCD_ENABLE) || defined(HAVE_LCD_SLEEP)
        /* PT-T15: the status bar draws nothing while the display is off
         * (sb_skin_update()), as when the 30 s return opens this screen in
         * the dark: drawn as it wakes, then all of it */
        bool lcd_on = lcd_active();
        if (lcd_on && !lcd_was_on)
        {
            header_again(false);
            redraw = all = true;
        }
        lcd_was_on = lcd_on;
#endif
        keep_screen_on();
        long now = pt.state == POM_IDLE ? idx : (ticks_left() + HZ - 1) / HZ;
        if (redraw || now != shown || pt.state != shown_state)
        {
            draw(idx, all || pt.state != shown_state);
            shown = now;
            shown_state = pt.state;
            redraw = all = false;
        }
        int action = get_action(CONTEXT_SETTINGS,
                                pt.state == POM_RUNNING ? HZ / 5 : HZ);
        switch (action)
        {
            case ACTION_SETTINGS_INC:
            case ACTION_SETTINGS_INCREPEAT:
            case ACTION_STD_NEXT:
            case ACTION_STD_NEXTREPEAT:
                if (pt.state == POM_IDLE && idx < STEPS - 1)
                    idx++;
                break;
            case ACTION_SETTINGS_DEC:
            case ACTION_SETTINGS_DECREPEAT:
            case ACTION_STD_PREV:
            case ACTION_STD_PREVREPEAT:
                if (pt.state == POM_IDLE && idx > 0)
                    idx--;
                break;
            case ACTION_SETTINGS_INCBIGSTEP:    /* the volume buttons */
                adjust_volume(1);
                break;
            case ACTION_SETTINGS_DECBIGSTEP:
                adjust_volume(-1);
                break;
            case ACTION_STD_OK:
                if (pt.state == POM_IDLE)
                {
                    int mins = MINS_MIN + idx * MINS_STEP;
                    if (global_settings.quaver_pomodoro_mins != mins)
                    {
                        global_settings.quaver_pomodoro_mins = mins;
                        settings_save();
                    }
                    timer_start(mins);
                }
                else
                    timer_pause(pt.state == POM_RUNNING);
                break;
            case ACTION_STD_CONTEXT:            /* hold OK */
                if (pt.state == POM_IDLE)
                    idx = mins_idx(25);         /* back to the usual */
                else
                {
                    if (yesno_pop(str(LANG_QUAVER_POMODORO_STOP)))
                        pt.state = POM_IDLE;
                    /* the question's dimmed the status bar too: drawn
                     * again, then off again */
                    header_again(true);
                    redraw = all = true;
                }
                break;
            case ACTION_STD_CANCEL:             /* BACK: it keeps running */
            case ACTION_STD_QUICKSCREEN:
                done = true;
                break;
            case ACTION_STD_MENU:               /* hold MENU: Home */
                quaver_home_request();
                done = true;
                break;
            case ACTION_REDRAW:
                /* B-T18: its header too. The status bar is off here and
                 * the screen keeps its pixels, so a redraw posted after a
                 * clear (apps/quaver.c's redraw_under(), after a power
                 * double press) left the top row empty */
                header_again(false);
                redraw = all = true;
                break;
            default:
                /* SFS-T12: hold BACK, the player page: back to it if
                 * opened over it, else it opens after (apps/quaver.c) */
                if (quaver_hold_back_held(action))
                {
                    quaver_pomodoro_hold_back();
                    done = true;
                }
                else if (default_event_handler(action) == SYS_USB_CONNECTED)
                    done = true;
                break;
        }
    }

    lcd_set_viewport(last);
    viewportmanager_theme_undo(SCREEN_MAIN, true);
}

/* PT-T04: the time left for the status bar (quaver_pomodoro_left()):
 * seconds, rounded up as the screen shows them, -1 with no timer */
int quaver_pomodoro_remaining(void)
{
    if (pt.state == POM_IDLE)
        return -1;
    return (int)((ticks_left() + HZ - 1) / HZ);
}

bool quaver_pomodoro_paused(void)
{
    return pt.state == POM_PAUSED;
}
