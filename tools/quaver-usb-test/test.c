/* Host test for apps/quaver_usb.c (UTL-T13): the status block reader
 * against the sample block shared with the companion
 * (usb-status-sample.bin), and the FAT walk that finds the block's sector
 * against FAT images made by run.sh.
 *   test sample <usb-status-sample.bin>
 *   test locate <image> <start sector> <file the block should hold>
 *   test absent <image> <start sector>   (no usable block: "Connected")
 * SPDX-License-Identifier: GPL-2.0-or-later */
#define QUAVER_USB_HOST_TEST
#include "../../apps/quaver_usb.c"

#include <stdio.h>
#include <stdlib.h>

static int fails;
#define CHECK(c) do { if (!(c)) { printf("FAIL %s:%d: %s\n", __FILE__, __LINE__, #c); fails++; } } while (0)

static int load(const char *path, unsigned char *buf, size_t size)
{
    FILE *f = fopen(path, "rb");
    size_t n;
    if (!f)
        return -1;
    n = fread(buf, 1, size, f);
    fclose(f);
    return (int)n;
}

static int sample(const char *path)
{
    unsigned char b[QVUS_BLOCK], c[QVUS_BLOCK];
    struct qvus s;

    CHECK(load(path, b, sizeof(b)) == QVUS_BLOCK);
    CHECK(qvus_parse(b, &s));
    CHECK(s.state == QVUS_SYNCING);
    CHECK(s.percent == 4000);
    CHECK(s.seq == 7);
    CHECK(s.files_done == 48 && s.files_total == 120);
    CHECK(s.bytes_done == 1234567890ULL && s.bytes_total == 3086419725ULL);
    CHECK(!strcmp(s.title, "Sigur R\xc3\xb3s \xe2\x80\x93 Hopp\xc3\xadpolla"));
    CHECK(!strcmp(s.message, "Syncing 48 of 120"));
    CHECK(s.kind == QVUS_SYNC);

    /* B1-T53: the kind at 276: a firmware install; an unknown one is a
     * sync's */
    memcpy(c, b, sizeof(c)); c[276] = 1;
    CHECK(qvus_parse(c, &s) && s.kind == QVUS_FIRMWARE && s.state == QVUS_SYNCING);
    memcpy(c, b, sizeof(c)); c[276] = 9;
    CHECK(qvus_parse(c, &s) && s.kind == QVUS_SYNC);

    /* B1-T56: under "Updating firmware", the step without the title's
     * "Updating firmware: " (which firmware from before B1-T53 shows
     * under "Syncing") */
    {
        struct qvus f;
        memset(&f, 0, sizeof(f));
        strcpy(f.message, "Updating firmware");
        strcpy(f.title, "Updating firmware: Copying 3 of 9 files");
        CHECK(!strcmp(qvus_firmware_step(&f), "Copying 3 of 9 files"));
        strcpy(f.title, "Copying 3 of 9 files"); /* the companion of B1-T53 */
        CHECK(!strcmp(qvus_firmware_step(&f), "Copying 3 of 9 files"));
        strcpy(f.title, "Updating firmware");    /* no step yet */
        CHECK(!strcmp(qvus_firmware_step(&f), ""));
        strcpy(f.title, "Updating firmware: ");
        CHECK(!strcmp(qvus_firmware_step(&f), ""));
        strcpy(f.title, "Updating firmwares: x"); /* not the message */
        CHECK(!strcmp(qvus_firmware_step(&f), "Updating firmwares: x"));
        f.message[0] = '\0';
        CHECK(!strcmp(qvus_firmware_step(&f), "Updating firmwares: x"));
    }

    /* not a block: magic, version, state */
    memcpy(c, b, sizeof(c)); c[0] = 'X';
    CHECK(!qvus_parse(c, &s));
    memcpy(c, b, sizeof(c)); c[4] = 2;
    CHECK(!qvus_parse(c, &s));
    memcpy(c, b, sizeof(c)); c[5] = 7;
    CHECK(!qvus_parse(c, &s));
    memset(c, 0, sizeof(c)); /* a reset block */
    CHECK(!qvus_parse(c, &s));

    /* a full 120-byte title (no NUL) stays inside its field */
    memcpy(c, b, sizeof(c));
    memset(c + 36, 'a', 120);
    CHECK(qvus_parse(c, &s) && strlen(s.title) == 120 &&
          !strcmp(s.message, "Syncing 48 of 120"));
    /* percent over 100% */
    c[6] = 0x10; c[7] = 0x27 + 1;
    CHECK(qvus_parse(c, &s) && s.percent == 10000);

    /* the header the firmware writes before USB: state 0 */
    qvus_header(c, 0x01020304);
    CHECK(qvus_parse(c, &s) && s.state == QVUS_NONE && s.seq == 0x01020304 &&
          !s.title[0] && !s.files_total);

    /* DB-T07: held, and the time in its message; the next state is none */
    c[5] = QVUS_HELD;
    CHECK(qvus_parse(c, &s) && s.state == QVUS_HELD);
    c[5] = QVUS_HELD + 1;
    CHECK(!qvus_parse(c, &s));
    static const char *const at[][2] = {
        { "Synced. Safe to unplug. Briefing at 05:30", "05:30" },
        { "Briefing at 05:30. Done: 3 added, 0 removed at 12:15", "05:30" },
        { "Briefing at 5:30 am", "5:30" }, { "a: b, at 123:45", "23:45" },
        { "Synced", "" }, { "", "" }, { ":", "" }, { "05:", "" }, { "5:99", "" },
    };
    for (unsigned i = 0; i < sizeof(at) / sizeof(at[0]); i++)
    {
        char t[6];
        strcpy(s.message, at[i][0]);
        qvus_briefing_at(&s, t);
        CHECK(!strcmp(t, at[i][1]));
    }
    printf("sample: %s\n", fails ? "FAIL" : "ok");
    return fails != 0;
}

static FILE *img;

static int read_img(uint64_t sector, void *buf)
{
    if (fseeko(img, (off_t)(sector * 512), SEEK_SET) ||
        fread(buf, 1, 512, img) != 512)
        return -1;
    return 0;
}

static int locate(const char *path, uint64_t start, const char *want_path)
{
    unsigned char buf[512], got[512], want[512];
    uint64_t sector = 0;

    img = fopen(path, "rb");
    CHECK(img != NULL);
    if (!img)
        return 1;
    CHECK(load(want_path, want, sizeof(want)) == 512);
    CHECK(qvus_locate(read_img, buf, start, &sector));
    CHECK(!read_img(sector, got) && !memcmp(got, want, sizeof(want)));
    /* not a FAT volume where there's none */
    CHECK(!qvus_locate(read_img, buf, start + 1, &sector));
    fclose(img);
    printf("locate %s: %s (sector %llu)\n", path, fails ? "FAIL" : "ok",
           (unsigned long long)sector);
    return fails != 0;
}

/* no block to find (missing, or not 4096 bytes): the screen then shows
 * "Connected" without sync status */
static int absent(const char *path, uint64_t start)
{
    unsigned char buf[512];
    uint64_t sector = 0;

    img = fopen(path, "rb");
    CHECK(img != NULL);
    if (!img)
        return 1;
    CHECK(!qvus_locate(read_img, buf, start, &sector));
    fclose(img);
    printf("absent %s: %s\n", path, fails ? "FAIL" : "ok");
    return fails != 0;
}

int main(int argc, char **argv)
{
    if (argc == 3 && !strcmp(argv[1], "sample"))
        return sample(argv[2]);
    if (argc == 4 && !strcmp(argv[1], "absent"))
        return absent(argv[2], strtoull(argv[3], NULL, 10));
    if (argc == 5 && !strcmp(argv[1], "locate"))
        return locate(argv[2], strtoull(argv[3], NULL, 10), argv[4]);
    fprintf(stderr, "usage: test sample <block> | test locate <image> <start> <block> | test absent <image> <start>\n");
    return 2;
}
