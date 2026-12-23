/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Mixes, several Sounds at once, each at its own level (SM-T01).
 *
 * Layer 0 plays through playback as a Sound does (apps/quaver_sounds.c:
 * its looping playlist, Now Playing, the volume, pause, the timers, the
 * per-kind volume), so everything a Sound does a mix does. Its level is
 * the playback channel's mixer level (mixer_channel_set_level(), a factor
 * kept apart from the amplitude pcmbuf's fades set).
 *
 * Layers 1.. are this file's: one thread ("quaver mix") streams each from
 * disk (FLAC with the stock libffmpegFLAC decoder, built in here; WAV),
 * scales it by its level, sums them and fills a ring of chunks that
 * PCM_MIXER_CHAN_QUAVER plays (its callback only hands out the next
 * chunk: nothing is decoded in interrupt context). Each layer loops on
 * its own: at its end it goes on from its first frame, in the same
 * stream, so a file made to loop loops without a gap.
 *
 * The channel follows playback: paused when it pauses (a short ramp),
 * on when it plays. The volume is applied after the mixer (software
 * volume), so the volume, Sounds' timer fade and the Pomodoro's fades act
 * on the whole mix. The mix ends when playback stops or plays something
 * other than layer 0's file.
 *
 * Layers 1.. must be 44.1 kHz (no resampler; the packs are), 1 or 2
 * channels: quaver_mix_layer_ok() reads the header. While playback's rate
 * isn't 44.1 kHz they're silent.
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
#include <stdarg.h>
#include <string.h>
#include "string-extra.h"
#include "strcasecmp.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "dir.h"
#include "audio.h"
#include "playback.h"
#include "appevents.h"
#include "pcm_mixer.h"
#include "pcm_sampr.h"
#include "usb.h"
#include "quaver.h"

/* The stock FLAC decoder (lib/rbcodec/codecs/libffmpegFLAC), built in
 * here: apps/apps.make gives this file codecs/lib's include path */
#include "libffmpegFLAC/decoder.c"
/* codeclib.h's names for the codecs' own (not built in) undone */
#undef strlen
#undef malloc
#undef calloc
#undef realloc
#undef free

/* the one thing it takes from codeclib.c (not built in): floor(log2(n)) */
const uint8_t bs_log2_tab[256] ICONST_ATTR = {
    0,0,1,1,2,2,2,2,3,3,3,3,3,3,3,3,4,4,4,4,4,4,4,4,4,4,4,4,4,4,4,4,
    5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,5,
    6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,
    6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,6,
    7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,
    7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,
    7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,
    7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7,7
};

#define SOUNDS_DIR      "/Sounds"
#define LAYERS          (QUAVER_MIX_MAX_LAYERS - 1) /* this file's */
#define RATE            SAMPR_44
#define CHUNK           2048            /* frames in a chunk */
#define CHUNKS          4               /* the ring: about 190 ms */
#define IN_SIZE         (24 * 1024)     /* a layer's read buffer */
#define FRAME_MAX       (16 * 1024)     /* the largest FLAC frame taken */
#define RAMP_STEPS      10              /* the pause ramp: 10 x 10 ms */
#define TAKEN_WAIT      (10 * 60 * HZ)  /* as apps/quaver.c's resume tries */
#define BAD_REOPEN      20              /* failed decodes, then the file again */

enum { T_FLAC, T_WAV };

/* what a file is, from its header */
struct hdr {
    int type;
    int channels;
    int wav_bytes;          /* WAV: bytes a sample (2 or 3) */
    off_t start;            /* the first frame (FLAC), the data (WAV) */
    off_t end;              /* the end of the file (FLAC) or of the data */
    FLACContext fc;         /* FLAC: STREAMINFO, then the decoder's */
};

struct layer {
    int fd;                 /* -1: not playing */
    struct hdr h;
    off_t pos;              /* the file position of in[in_len] */
    int in_pos, in_len;
    int out_pos, out_len;   /* decoded frames not yet mixed */
    int32_t gain, target;   /* Q16 */
    int bad;                /* SM-T06: decodes failed in a row */
    int32_t dec[2][MAX_BLOCKSIZE];
    uint8_t in[IN_SIZE + FLAC_MAX_OVERREAD];
};

static struct layer layers[LAYERS];
static int16_t ring[CHUNKS][CHUNK * 2] MEM_ALIGN_ATTR;
static int16_t silence[CHUNK * 2] MEM_ALIGN_ATTR;
static int32_t acc[CHUNK * 2];
static volatile unsigned produced, consumed;
static volatile unsigned underruns;

#ifdef QUAVER_MIX_TEST
/* The cap's measurement (test builds only): the thread's own time and the
 * time in read(), per step of the test mix */
#if CONFIG_CPU == X1000 && !defined(SIMULATOR)
#define NOW_US()   ((uint32_t)(__ost_read64() / OST_TICKS_PER_US))
#elif defined(SIMULATOR)
#include <time.h>
static uint32_t NOW_US(void)
{
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec * 1000000u + t.tv_nsec / 1000;
}
#else
#define NOW_US()   ((uint32_t)current_tick * (1000000 / HZ))
#endif
static uint32_t busy_us, read_us, worst_us, chunks_mixed;
static void test_step(void);
#define STAT_START()    uint32_t t0_ = NOW_US()
#define STAT_ADD(v)     (v) += NOW_US() - t0_
#else
#define STAT_START()    do {} while (0)
#define STAT_ADD(v)     do {} while (0)
#endif
static int mixing = QUAVER_MIX_MAX_LAYERS;  /* layers mixed (the test's step) */

static struct quaver_mix cur;   /* the mix playing, its live levels */
static volatile bool on;        /* cur is playing (or paused) */
static char layer0[MAX_PATH];   /* its file's path */

/* --- the header: what a layer can be ------------------------------------ */

static uint32_t le32(const uint8_t *b)
{
    return b[0] | b[1] << 8 | b[2] << 16 | (uint32_t)b[3] << 24;
}

/* FLAC: STREAMINFO into fc and the first frame's offset; false if it
 * can't be a layer */
static bool flac_header(int fd, struct hdr *h)
{
    FLACContext *fc = &h->fc;
    uint8_t b[34];
    bool last = false, found = false;

    memset(fc, 0, sizeof(*fc));
    if (read(fd, b, 4) != 4 || memcmp(b, "fLaC", 4))
        return false;
    while (!last)
    {
        if (read(fd, b, 4) != 4)
            return false;
        last = b[0] & 0x80;
        uint32_t len = b[1] << 16 | b[2] << 8 | b[3];
        if ((b[0] & 0x7f) == 0 && len >= 34 && !found)
        {
            if (read(fd, b, 34) != 34)
                return false;
            fc->min_blocksize = b[0] << 8 | b[1];
            fc->max_blocksize = b[2] << 8 | b[3];
            fc->min_framesize = b[4] << 16 | b[5] << 8 | b[6];
            fc->max_framesize = b[7] << 16 | b[8] << 8 | b[9];
            fc->samplerate = b[10] << 12 | b[11] << 4 | b[12] >> 4;
            fc->channels = ((b[12] & 0x0e) >> 1) + 1;
            fc->bps = (((b[12] & 0x01) << 4) | (b[13] >> 4)) + 1;
            fc->stream_bps = fc->bps;
            len -= 34;
            found = true;
        }
        if (len && lseek(fd, len, SEEK_CUR) < 0)
            return false;
    }
    h->start = lseek(fd, 0, SEEK_CUR);
    h->end = lseek(fd, 0, SEEK_END);
    h->channels = fc->channels;
    return found && h->end > h->start && fc->samplerate == RATE &&
           fc->channels <= 2 && fc->bps <= 24 && fc->max_blocksize <= MAX_BLOCKSIZE &&
           fc->max_framesize > 0 && fc->max_framesize <= FRAME_MAX;
}

/* WAV: PCM, 16 or 24 bits, its data's start and end */
static bool wav_header(int fd, struct hdr *h)
{
    uint8_t b[24];
    bool fmt = false;

    if (read(fd, b, 12) != 12 || memcmp(b, "RIFF", 4) ||
        memcmp(b + 8, "WAVE", 4))
        return false;
    while (read(fd, b, 8) == 8)
    {
        uint32_t len = le32(b + 4);
        if (!memcmp(b, "fmt ", 4) && len >= 16)
        {
            if (read(fd, b, 16) != 16)
                return false;
            int tag = b[0] | b[1] << 8, bits = b[14] | b[15] << 8;
            h->channels = b[2] | b[3] << 8;
            if ((tag != 1 && tag != 0xfffe) || le32(b + 4) != RATE ||
                h->channels < 1 || h->channels > 2 ||
                (bits != 16 && bits != 24))
                return false;
            h->wav_bytes = bits / 8;
            fmt = true;
            len -= 16;
        }
        else if (!memcmp(b, "data", 4))
        {
            h->start = lseek(fd, 0, SEEK_CUR);
            h->end = h->start + len;
            return fmt && len >= (uint32_t)(h->channels * h->wav_bytes);
        }
        if (lseek(fd, len + (len & 1), SEEK_CUR) < 0)
            return false;
    }
    return false;
}

/* the file open at its first frame or data, -1 if it can't be a layer */
static int hdr_open(struct hdr *h, const char *file)
{
    char path[MAX_PATH];
    const char *dot = strrchr(file, '.');

    snprintf(path, sizeof(path), SOUNDS_DIR "/%s", file);
    if (!dot || (strcasecmp(dot, ".flac") && strcasecmp(dot, ".wav")))
        return -1;
    int fd = open(path, O_RDONLY);
    if (fd < 0)
        return -1;
    memset(h, 0, sizeof(*h));
    h->type = strcasecmp(dot, ".flac") ? T_WAV : T_FLAC;
    bool ok = h->type == T_FLAC ? flac_header(fd, h) : wav_header(fd, h);
    if (!ok || lseek(fd, h->start, SEEK_SET) != h->start)
    {
        close(fd);
        return -1;
    }
    return fd;
}

bool quaver_mix_layer_ok(const char *file)
{
    struct hdr h;
    if (!file)
        return false;
    int fd = hdr_open(&h, file);
    if (fd < 0)
        return false;
    close(fd);
    return true;
}

/* --- a layer's samples --------------------------------------------------- */

/* The read buffer topped up. At the end (WAV: of its data) it goes on
 * from the first frame: the buffer holds the file looped, and a file made
 * to loop decodes on across its end without a gap */
static void fill(struct layer *l)
{
    if (l->in_pos)
    {
        l->in_len -= l->in_pos;
        memmove(l->in, l->in + l->in_pos, l->in_len);
        l->in_pos = 0;
    }
    bool looped = false;
    while (l->in_len < IN_SIZE)
    {
        size_t want = MIN((off_t)(IN_SIZE - l->in_len), l->h.end - l->pos);
        STAT_START();
        ssize_t n = want ? read(l->fd, l->in + l->in_len, want) : 0;
        STAT_ADD(read_us);
        if (n > 0)
        {
            l->in_len += n;
            l->pos += n;
            looped = false;
        }
        else if (n < 0 || looped ||
                 lseek(l->fd, l->h.start, SEEK_SET) != l->h.start)
            break;      /* an error, or nothing to read */
        else
        {
            l->pos = l->h.start;
            looped = true;
        }
    }
    memset(l->in + l->in_len, 0, FLAC_MAX_OVERREAD);
}

/* The next frames decoded into dec[]; false at an error (the layer's
 * silent from then) */
static bool decode(struct layer *l)
{
    l->out_pos = l->out_len = 0;
    if (l->h.type == T_WAV)
    {
        int fb = l->h.channels * l->h.wav_bytes;
        if (l->in_len - l->in_pos < fb)
            fill(l);
        int n = MIN((l->in_len - l->in_pos) / fb, MAX_BLOCKSIZE);
        if (n <= 0)
            return false;
        const uint8_t *p = l->in + l->in_pos;
        for (int i = 0; i < n; i++)
            for (int c = 0; c < l->h.channels; c++)
            {
                uint32_t u = l->h.wav_bytes == 2 ?
                    (uint32_t)(p[0] | p[1] << 8) << 16 :
                    (uint32_t)(p[0] | p[1] << 8 | p[2] << 16) << 8;
                int32_t s = (int32_t)u;     /* the sample in the top bits */
                l->dec[c][i] = s >> (32 - FLAC_OUTPUT_DEPTH);
                p += l->h.wav_bytes;
            }
        l->in_pos += n * fb;
        l->out_len = n;
        return true;
    }

    /* FLAC: a whole frame in the buffer */
    if (l->in_len - l->in_pos < FRAME_MAX)
        fill(l);
    FLACContext *fc = &l->h.fc;
    fc->decoded[0] = l->dec[0];
    fc->decoded[1] = l->dec[1];
    if (flac_decode_frame(fc, l->in + l->in_pos, l->in_len - l->in_pos,
                          yield) != 0)
        return false;
    l->in_pos += fc->gb.index / 8;
    l->out_len = fc->blocksize;
    return true;
}

/* SM-T06: a decode that failed (a read error, bytes that aren't a frame:
 * a tag after the last frame, a damaged one) doesn't end the layer: the
 * next frame's sync is looked for, and after BAD_REOPEN failures in a row
 * the file is opened again from its start. A file that can't be opened is
 * tried again every BAD_REOPEN chunks. */
static void reopen(struct layer *l, int k)
{
    if (l->fd >= 0)
        close(l->fd);
    l->fd = hdr_open(&l->h, cur.layer[k + 1].file);
    l->pos = l->h.start;
    l->in_pos = l->in_len = l->out_pos = l->out_len = 0;
}

static void recover(struct layer *l, int k)
{
    if (++l->bad % BAD_REOPEN == 0)
    {
        reopen(l, k);
        return;
    }
    if (l->h.type != T_FLAC)
        return;     /* WAV: the read goes on (or loops) next time */
    int i = l->in_pos + 1;
    while (i + 1 < l->in_len &&
           !(l->in[i] == 0xff && (l->in[i + 1] & 0xfe) == 0xf8))
        i++;
    l->in_pos = MIN(i, l->in_len);
}

/* --- the mix ---------------------------------------------------------- */

static int32_t gain_of(int level)
{
    level = MAX(0, MIN(100, level));
    return level * level * MIX_AMP_UNITY / (100 * 100);
}

/* One chunk: each layer added at its gain (ramped to its target over the
 * chunk, so a level changed live doesn't click), clipped */
static void mix_chunk(int16_t *out)
{
    memset(acc, 0, sizeof(acc));
    for (int k = 0; k < LAYERS && k + 1 < mixing; k++)
    {
        struct layer *l = &layers[k];
        if (l->fd < 0)
        {
            if (++l->bad % BAD_REOPEN == 0)
                reopen(l, k);   /* the file again (SM-T06) */
            continue;
        }
        int32_t g = l->gain, step = (l->target - l->gain) / CHUNK;
        for (int f = 0; f < CHUNK; f++)
        {
            if (l->out_pos >= l->out_len && !decode(l))
            {
                recover(l, k);  /* silent for the rest of this chunk */
                break;
            }
            l->bad = 0;
            int i = l->out_pos++;
            int32_t a = l->dec[0][i] >> (FLAC_OUTPUT_DEPTH - 16);
            int32_t b = l->h.channels > 1 ?
                        l->dec[1][i] >> (FLAC_OUTPUT_DEPTH - 16) : a;
            acc[2 * f]     += (a * g) >> 16;
            acc[2 * f + 1] += (b * g) >> 16;
            g += step;
        }
        l->gain = l->target;
    }
    for (int i = 0; i < CHUNK * 2; i++)
        out[i] = MAX(-32768, MIN(32767, acc[i]));
}

/* The mixer's: the next chunk, silence if none is ready. The one handed
 * out is read until the next call: the thread fills only the others */
static void get_more(const void **start, size_t *size)
{
    if (produced != consumed)
    {
        *start = ring[consumed % CHUNKS];
        consumed++;
    }
    else
    {
        *start = silence;
        underruns++;
    }
    *size = sizeof(silence);
}

/* --- the thread ------------------------------------------------------- */

static void start_thread(void);

enum { Q_START = 1, Q_STOP };

static struct event_queue q SHAREDBSS_ATTR;
static long stack[DEFAULT_STACK_SIZE * 2 / sizeof(long)];
static bool started;


static void layers_close(void)
{
    for (int k = 0; k < LAYERS; k++)
        if (layers[k].fd >= 0)
        {
            close(layers[k].fd);
            layers[k].fd = -1;
        }
}

/* the mix's end: layer 0 back at the full level */
static void channel_stop(void)
{
    mixer_channel_stop(PCM_MIXER_CHAN_QUAVER);
    mixer_channel_set_level(PCM_MIXER_CHAN_PLAYBACK, MIX_AMP_UNITY);
    layers_close();
}

static void layers_open(void)
{
    layers_close();
    for (int k = 0; k < LAYERS; k++)
    {
        struct layer *l = &layers[k];
        l->fd = -1;
        if (k + 1 >= cur.count)
            continue;
        l->fd = hdr_open(&l->h, cur.layer[k + 1].file);
        l->pos = l->h.start;
        l->in_pos = l->in_len = l->out_pos = l->out_len = l->bad = 0;
        l->gain = l->target = gain_of(cur.layer[k + 1].level);
    }
    produced = consumed = 0;
}

static void thread(void)
{
    static const struct mixer_play_cbs cbs = { .get_more = get_more };
    struct queue_event ev;
    bool running = false;   /* the channel started */
    bool seen = false;      /* playback seen playing since the start */
    long since = 0;         /* the start */
    bool playing = false;   /* not paused (the ramp's direction) */
    int ramp = 0;           /* 0..RAMP_STEPS */
    long stopped = 0;       /* SM-T06: when playback was seen stopped, 0 if not */
    bool taken = false;     /* SM-T06: stopped for its memory: waiting */

    while (1)
    {
        /* every 10 ms while a mix plays (10 a second while it waits for
         * playback to resume); asleep otherwise */
        if (on)
            queue_wait_w_tmo(&q, &ev, stopped ? HZ / 10 : HZ / 100);
        else
            queue_wait(&q, &ev);
        switch (ev.id)
        {
            case Q_START:
                channel_stop();
                layers_open();
                mixer_channel_set_level(PCM_MIXER_CHAN_PLAYBACK,
                                        gain_of(cur.layer[0].level));
                running = playing = seen = taken = false;
                ramp = 0;
                stopped = 0;
                since = current_tick;
                break;
            case Q_STOP:
                channel_stop();
                running = playing = false;
                break;
            case SYS_USB_CONNECTED:
                /* B-T22: the queue is in USB's broadcast list, so USB waits
                 * for this ack: without it the card was never handed to
                 * the computer until a reboot, once a mix had played. The
                 * mix ends and its files close first (the card is the
                 * computer's until the cable comes out) */
                on = false;
                channel_stop();
                running = playing = false;
                usb_acknowledge(SYS_USB_CONNECTED_ACK, ev.data);
                usb_wait_for_disconnect(&q);
                break;
        }
        if (!on)
            continue;

        /* follow playback: paused, a ramp down; stopped, the mix ends,
         * unless the stop took playback's memory (below) */
        int st = audio_status();
        if (st & AUDIO_STATUS_PLAY)
        {
            seen = true;
            stopped = 0;
            taken = false;  /* resumed: the layers carry on */
        }
        else if (!seen && TIME_BEFORE(current_tick, since + 5 * HZ))
            continue;   /* not started yet */
        else
        {
            if (running)
            {
                mixer_channel_stop(PCM_MIXER_CHAN_QUAVER);
                running = playing = false;
            }
            if (!stopped)
                stopped = current_tick | 1;
            /* SM-T06: a stop that took playback's buffer (the database's
             * commit, B1-T78: audio_buffer_size() 0 within a second) is
             * resumed by apps/quaver.c once there's memory again, layer 0
             * alone: the mix waits for it, as long as that resume tries.
             * Anything else that stops it (STOP, the timer) ends the mix */
            if (!taken && audio_buffer_size() == 0)
                taken = true;
            long wait = taken ? TAKEN_WAIT : HZ;
            if (TIME_AFTER(current_tick, stopped + wait))
            {
                on = false;
                channel_stop();
            }
            continue;
        }
        bool want = !(st & AUDIO_STATUS_PAUSE) &&
                    mixer_get_frequency() == RATE;

        /* the ring kept full */
        while (produced - consumed < CHUNKS - 1)
        {
#ifdef QUAVER_MIX_TEST
            uint32_t t = NOW_US();
            mix_chunk(ring[produced % CHUNKS]);
            t = NOW_US() - t;
            busy_us += t;
            worst_us = MAX(worst_us, t);
            chunks_mixed++;
            test_step();
#else
            mix_chunk(ring[produced % CHUNKS]);
#endif
            produced++;
        }

        /* the channel stopped by anyone else (the mixer's own reset): on
         * again, not silent for good (SM-T06) */
        if (running &&
            mixer_channel_status(PCM_MIXER_CHAN_QUAVER) == CHANNEL_STOPPED)
            running = playing = false;
        if (want && !running)
        {
            mixer_channel_set_amplitude(PCM_MIXER_CHAN_QUAVER, MIX_AMP_MUTE);
            mixer_channel_play_data(PCM_MIXER_CHAN_QUAVER, &cbs, NULL, 0);
            running = playing = true;
            ramp = 0;
        }
        else if (running && want != playing)
        {
            playing = want;
            if (want)
                mixer_channel_play_pause(PCM_MIXER_CHAN_QUAVER, true);
        }
        if (running)
        {
            int to = playing ? RAMP_STEPS : 0;
            if (ramp != to)
            {
                ramp += playing ? 1 : -1;
                mixer_channel_set_amplitude(PCM_MIXER_CHAN_QUAVER,
                                            MIX_AMP_UNITY * ramp / RAMP_STEPS);
                if (!ramp)
                    mixer_channel_play_pause(PCM_MIXER_CHAN_QUAVER, false);
            }
        }
    }
}

/* SM-T06: the same file as the first layer's: case aside (FAT's), and
 * after a volume's prefix (SM-T09: dircache's "/<microSD0>/Sounds/...") */
static bool is_layer0(const char *path)
{
    return !strcasecmp(quaver_path_unvolumed(path),
                       quaver_path_unvolumed(layer0));
}

/* In the audio thread: a track that isn't layer 0's file ends the mix
 * (PLAYBACK_EVENT_TRACK_CHANGE, from quaver.c's one handler, B-T19; nothing
 * until a mix plays) */
void quaver_mix_track_change(const struct track_event *ev)
{
    if (on && ev && ev->id3 && !is_layer0(ev->id3->path))
    {
        on = false;
        queue_post(&q, Q_STOP, 0);
    }
}

static void start_thread(void)
{
    if (started)
        return;
    for (int k = 0; k < LAYERS; k++)
        layers[k].fd = -1;
    queue_init(&q, true);
    create_thread(thread, stack, sizeof(stack), 0, "quaver mix"
                  IF_PRIO(, PRIORITY_PLAYBACK) IF_COP(, CPU));
    started = true;
}


#ifdef QUAVER_MIX_TEST
/* --- the cap's measurement (test builds only, SM-T01) -------------------
 *
 * With /.quaver/mix-test.txt on the card (empty is fine), a Sound picked
 * in the list starts a test mix: that Sound, then every file in /Sounds
 * that can be a layer, over and over to 12 layers. It mixes 2 layers for a
 * minute, then 3, ... up to 12, and appends a line for each to
 * /.quaver/mix-stats.txt: the thread's time per second of audio (its CPU
 * share), the part of it in read(), the slowest chunk against a chunk's
 * own length, and the underruns (a chunk late: a gap heard). */

#define TEST_FILE   "/.quaver/mix-test.txt"
#define STATS_FILE  "/.quaver/mix-stats.txt"
#define TEST_STEP   60      /* s of audio each */

static bool testing;
static unsigned test_underruns;

static void stats_line(const char *fmt, ...)
{
    char buf[200];
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(buf, sizeof(buf), fmt, ap);
    va_end(ap);
    int fd = open(STATS_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd >= 0)
    {
        write(fd, buf, strlen(buf));
        close(fd);
    }
}

static void test_reset(void)
{
    busy_us = read_us = worst_us = chunks_mixed = 0;
    test_underruns = underruns;
}

/* after each chunk: a step's minute done, its line, and one more layer */
static void test_step(void)
{
    if (!testing || chunks_mixed < (uint32_t)TEST_STEP * RATE / CHUNK)
        return;
    uint32_t audio_us = (uint64_t)chunks_mixed * CHUNK * 1000000 / RATE;
    uint32_t chunk_us = (uint64_t)CHUNK * 1000000 / RATE;
    stats_line("layers %2d: cpu %3lu.%lu%%  read %3lu.%lu%%  "
               "worst chunk %lu us of %lu  underruns %u\n", mixing,
               (unsigned long)(busy_us / (audio_us / 1000)),
               (unsigned long)(busy_us / (audio_us / 10000) % 10),
               (unsigned long)(read_us / (audio_us / 1000)),
               (unsigned long)(read_us / (audio_us / 10000) % 10),
               (unsigned long)worst_us, (unsigned long)chunk_us,
               underruns - test_underruns);
    if (mixing < cur.count)
        mixing++;
    else
    {
        stats_line("done\n");
        testing = false;
    }
    test_reset();
}

/* a Sound picked in the list (apps/quaver_sounds.c, test builds only) */
void quaver_mix_test(const char *file)
{
    struct quaver_mix m;
    int fd = open(TEST_FILE, O_RDONLY);
    if (fd < 0)
        return;
    close(fd);

    memset(&m, 0, sizeof(m));
    strmemccpy(m.name, "Test", sizeof(m.name));
    strmemccpy(m.layer[0].file, file, sizeof(m.layer[0].file));
    m.layer[0].level = 50;
    m.count = 1;
    while (m.count < QUAVER_MIX_MAX_LAYERS)
    {
        int found = 0;
        DIR *d = opendir(SOUNDS_DIR);
        struct dirent *e;
        while (d && (e = readdir(d)) && m.count < QUAVER_MIX_MAX_LAYERS)
            if (e->d_name[0] != '.' &&
                strlen(e->d_name) < sizeof(m.layer[0].file) &&
                quaver_mix_layer_ok(e->d_name))
            {
                strmemccpy(m.layer[m.count].file, e->d_name,
                           sizeof(m.layer[0].file));
                m.layer[m.count++].level = 50;
                found++;
            }
        if (d)
            closedir(d);
        if (!found)
            break;
    }
    stats_line("test mix: %d layers (%s first), %d s a step\n",
               m.count, file, TEST_STEP);
    if (m.count < 2)
        return;
    start_thread();
    on = false;
    queue_post(&q, Q_STOP, 0);
    snprintf(layer0, sizeof(layer0), SOUNDS_DIR "/%s", m.layer[0].file);
    cur = m;
    mixing = 2;
    testing = true;
    test_reset();
    on = true;
    queue_post(&q, Q_START, 0);
}
#endif /* QUAVER_MIX_TEST */

/* --- the contract (apps/quaver.h) ------------------------------------- */

/* SM-T10: the mix quaver_mix_play() is starting, while its first layer
 * starts (quaver_mix_of()) */
static const struct quaver_mix *starting;

bool quaver_mix_play(const struct quaver_mix *m)
{
    if (!m || m->count < 1 || m->count > QUAVER_MIX_MAX_LAYERS)
        return false;
    start_thread();
    on = false;
    queue_post(&q, Q_STOP, 0);
    snprintf(layer0, sizeof(layer0), SOUNDS_DIR "/%s", m->layer[0].file);
    starting = m;
    bool ok = quaver_sounds_play_file(m->layer[0].file);
    starting = NULL;
    if (!ok)
        return false;
    cur = *m;
    cur.name[sizeof(cur.name) - 1] = '\0';
    mixing = cur.count;
#ifdef QUAVER_MIX_TEST
    testing = false;
#endif
    for (int i = 0; i < cur.count; i++)
    {
        cur.layer[i].file[sizeof(cur.layer[i].file) - 1] = '\0';
        cur.layer[i].level = MIN(cur.layer[i].level, 100);
    }
    on = true;
    queue_post(&q, Q_START, 0);
    return true;
}

void quaver_mix_stop(void)
{
    if (!on)
        return;
    on = false;
    queue_post(&q, Q_STOP, 0);
}

/* the channel's level (its amplitude is the pause ramp's): -12 dB as
 * pcmbuf_soft_mode() (amplitude >> 2), whether a mix plays or not */
void quaver_mix_duck(bool on)
{
    mixer_channel_set_level(PCM_MIXER_CHAN_QUAVER,
                            on ? MIX_AMP_UNITY / 4 : MIX_AMP_UNITY);
}

void quaver_mix_set_level(int i, int level)
{
    if (!on || i < 0 || i >= cur.count)
        return;
    level = MAX(0, MIN(100, level));
    cur.layer[i].level = level;
    if (i == 0)
        mixer_channel_set_level(PCM_MIXER_CHAN_PLAYBACK, gain_of(level));
    else
        layers[i - 1].target = gain_of(level);  /* the next chunk's */
}

const struct quaver_mix *quaver_mix_current(void)
{
    return on ? &cur : NULL;
}

const struct quaver_mix *quaver_mix_of(const char *path)
{
    const struct quaver_mix *m = starting ? starting : on ? &cur : NULL;
    return m && path && layer0[0] && is_layer0(path) ? m : NULL;
}
