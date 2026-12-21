/* Host test for part 1 of apps/quaver_mixes.c, see run.sh.
 * SPDX-License-Identifier: GPL-2.0-or-later */
#define QUAVER_MIXES_HOST_TEST
#include <stdarg.h>
/* as apps/quaver.h has them (SM-T01); run.sh passes QUAVER_MIX_MAX_LAYERS
 * from there */
#define MX_LEVEL_MAX 100
struct quaver_mix_layer { char file[64]; unsigned char level; };
struct quaver_mix { char name[32]; int count;
                    struct quaver_mix_layer layer[QUAVER_MIX_MAX_LAYERS];
                    unsigned char master; /* SM-T05 */ };
#include "../../apps/quaver_mixes.c"

static int failed;
#define OK(what) do { bool ok_ = (what); failed += !ok_; \
    printf("%s %s:%d %s\n", ok_ ? "ok  " : "FAIL", __func__, __LINE__, #what); } while (0)

static char buf[MX_LINE + 1];

static bool parse(const char *s, struct quaver_mix *m)
{
    snprintf(buf, sizeof(buf), "%s", s);
    return mx_parse(buf, m);
}

static struct quaver_mix mix(const char *name, int n, ...)
{
    struct quaver_mix m;
    va_list ap;
    memset(&m, 0, sizeof(m));
    snprintf(m.name, sizeof(m.name), "%s", name);
    m.count = n;
    m.master = MX_LEVEL_MAX;
    va_start(ap, n);
    for (int i = 0; i < n; i++)
    {
        snprintf(m.layer[i].file, sizeof(m.layer[i].file), "%s",
                 va_arg(ap, const char *));
        m.layer[i].level = va_arg(ap, int);
    }
    va_end(ap);
    return m;
}

static bool same(const struct quaver_mix *a, const struct quaver_mix *b)
{
    if (strcmp(a->name, b->name) || a->count != b->count ||
        a->master != b->master)
        return false;
    for (int i = 0; i < a->count; i++)
        if (strcmp(a->layer[i].file, b->layer[i].file) ||
            a->layer[i].level != b->layer[i].level)
            return false;
    return true;
}

/* format, then parse: the same mix */
static bool round_trip(const struct quaver_mix *m)
{
    struct quaver_mix back;
    char line[MX_LINE + 1];
    if (!mx_format(m, line, sizeof(line)))
        return false;
    if (strchr(line, '\n') || strchr(line, '\r'))
        return false;
    return parse(line, &back) && same(m, &back);
}

static void format(void)
{
    struct quaver_mix m = mix("Rainy cabin", 2, "Rain.flac", 80,
                              "Crackling fire.mp3", 35);
    char line[MX_LINE + 1];
    OK(mx_format(&m, line, sizeof(line)) &&
       !strcmp(line, "Rainy cabin|Rain.flac:80|Crackling fire.mp3:35"));
    m = mix("a|b:c\\d#e", 1, "x:y|z.ogg", 0);
    OK(mx_format(&m, line, sizeof(line)) &&
       !strcmp(line, "a\\|b\\:c\\\\d\\#e|x\\:y\\|z.ogg:0"));
    m = mix("Empty", 0);
    OK(mx_format(&m, line, sizeof(line)) && !strcmp(line, "Empty"));
    m = mix("", 0);
    OK(!mx_format(&m, line, sizeof(line)));
    m = mix("Bad", 0);
    m.count = QUAVER_MIX_MAX_LAYERS + 1;
    OK(!mx_format(&m, line, sizeof(line)));
    m.count = -1;
    OK(!mx_format(&m, line, sizeof(line)));
    m = mix("Rain", 1, "Rain.flac", 80);
    OK(!mx_format(&m, line, 10));   /* too small: refused, not cut */
    OK(mx_format(&m, line, 18) && !strcmp(line, "Rain|Rain.flac:80"));
    OK(!mx_format(&m, line, 17));
}

static void round_trips(void)
{
    struct quaver_mix m;
    const char *odd[] = {
        "a|b", "a:b", "\\", "\\\\|", "|", ":", "#hash", "# space", "x\\",
        "ends with |", "line\nbreak", "cr\rhere", "  spaces  ", "Café ☕",
        "\\n not a break", "a\\:b", "::||::", "#",
    };
    for (unsigned i = 0; i < sizeof(odd) / sizeof(*odd); i++)
    {
        m = mix(odd[i], 2, odd[i], 1, "plain.mp3", 100);
        bool ok = round_trip(&m);
        if (!ok)
            printf("     odd name %u: \"%s\"\n", i, odd[i]);
        OK(ok);
    }
    /* longest name and file, every layer, each byte escaped */
    m = mix("", 0);
    memset(m.name, '|', sizeof(m.name) - 1);
    m.count = QUAVER_MIX_MAX_LAYERS;
    for (int i = 0; i < m.count; i++)
    {
        memset(m.layer[i].file, ':', sizeof(m.layer[i].file) - 1);
        m.layer[i].level = MX_LEVEL_MAX;
    }
    OK(round_trip(&m));
    m.master = 0;           /* and the volume's field too (SM-T05) */
    OK(round_trip(&m));
    m = mix("Levels", 3, "a", 0, "b", 50, "c", MX_LEVEL_MAX);
    OK(round_trip(&m));
}

static void parsing(void)
{
    struct quaver_mix m;
    OK(!parse("", &m));
    OK(!parse("\r\n", &m));
    OK(!parse("# Quaver mixes", &m));
    OK(!parse("#Rain|Rain.flac:5", &m));        /* a comment */
    OK(parse("\\#Rain|Rain.flac:5", &m) && !strcmp(m.name, "#Rain"));
    OK(!parse("|Rain.flac:50", &m));            /* no name */
    OK(parse("Rain|Rain.flac:50\r\n", &m) && m.count == 1 &&
       !strcmp(m.layer[0].file, "Rain.flac") && m.layer[0].level == 50);
    OK(parse("\xef\xbb\xbfRain|Rain.flac:50", &m) && !strcmp(m.name, "Rain"));
    OK(parse("Only a name", &m) && m.count == 0);
    OK(parse("Trailing|", &m) && m.count == 0);
    /* not layers: skipped, the others kept */
    OK(parse("M|a.mp3|b.mp3:|:5|c.mp3:x|d.mp3:5x|e.mp3:-1|f.mp3:7", &m) &&
       m.count == 1 && !strcmp(m.layer[0].file, "f.mp3") &&
       m.layer[0].level == 7);
    /* later: more ':' parts and fields with none, ignored */
    OK(parse("M|a.mp3:40:pan=-20:x|future-field|b.mp3:60", &m) &&
       m.count == 2 && m.layer[0].level == 40 &&
       !strcmp(m.layer[1].file, "b.mp3") && m.layer[1].level == 60);
    /* a level past the most: the most */
    OK(parse("M|a.mp3:250|b.mp3:99999999999999999999", &m) && m.count == 2 &&
       m.layer[0].level == MX_LEVEL_MAX &&
       m.layer[1].level == MX_LEVEL_MAX);
    OK(parse("M|a.mp3:007", &m) && m.layer[0].level == 7);
    /* the same file twice is two layers */
    OK(parse("M|a.mp3:1|a.mp3:2", &m) && m.count == 2);
    /* layers past the most: the first ones */
    char line[512] = "Many", last[16];
    snprintf(last, sizeof(last), "%d.mp3", QUAVER_MIX_MAX_LAYERS - 1);
    for (int i = 0; i < QUAVER_MIX_MAX_LAYERS + 3; i++)
        snprintf(line + strlen(line), sizeof(line) - strlen(line),
                 "|%d.mp3:%d", i, i);
    OK(parse(line, &m) && m.count == QUAVER_MIX_MAX_LAYERS &&
       !strcmp(m.layer[QUAVER_MIX_MAX_LAYERS - 1].file, last));
    /* a backslash at the end, or before a plain letter */
    OK(parse("a\\|b.mp3:1\\", &m) && !strcmp(m.name, "a|b.mp3:1\\") &&
       m.count == 0);
    OK(parse("\\a\\b|\\c.mp3:1", &m) && !strcmp(m.name, "ab") &&
       !strcmp(m.layer[0].file, "c.mp3"));
}

static void truncation(void)
{
    struct quaver_mix m;
    char line[300];
    /* a name too long (by hand): cut on a whole character */
    snprintf(line, sizeof(line), "%s|a.mp3:1",
             "123456789012345678901234567890\xc3\xa9\xc3\xa9");
    OK(parse(line, &m) && strlen(m.name) == 30 && m.count == 1);
    snprintf(line, sizeof(line), "%s|a.mp3:1",
             "12345678901234567890123456789\xe2\x98\x95xyz");
    OK(parse(line, &m) && strlen(m.name) == 29);
    snprintf(line, sizeof(line), "%s|a.mp3:1",
             "1234567890123456789012345678901\xc3\xa9");
    OK(parse(line, &m) && strlen(m.name) == 31);
    /* a file too long: kept, cut (it'll show as missing) */
    char file[100];
    memset(file, 'f', 90);
    file[90] = '\0';
    snprintf(line, sizeof(line), "M|%s:5", file);
    OK(parse(line, &m) && m.count == 1 && strlen(m.layer[0].file) == 63 &&
       m.layer[0].level == 5);
}

/* SM-T05: the mix's volume */
static void volume(void)
{
    struct quaver_mix m = mix("Night", 2, "Ocean.flac", 80, "Rain.wav", 30);
    char line[MX_LINE + 1];
    /* 100 writes no field: the line as before SM-T05 */
    OK(mx_format(&m, line, sizeof(line)) &&
       !strcmp(line, "Night|Ocean.flac:80|Rain.wav:30"));
    m.master = 60;
    OK(mx_format(&m, line, sizeof(line)) &&
       !strcmp(line, "Night|volume=60|Ocean.flac:80|Rain.wav:30"));
    OK(round_trip(&m));
    m.master = 0;
    OK(mx_format(&m, line, sizeof(line)) &&
       !strcmp(line, "Night|volume=0|Ocean.flac:80|Rain.wav:30"));
    OK(round_trip(&m));
    m.master = 55;
    OK(round_trip(&m));
    /* an old line (no field): 100 */
    OK(parse("Night|Ocean.flac:80|Rain.wav:30", &m) &&
       m.master == MX_LEVEL_MAX && m.count == 2);
    OK(parse("Only a name", &m) && m.master == MX_LEVEL_MAX);
    /* the field anywhere after the name; the layers as they were */
    OK(parse("Night|volume=40|a.flac:10", &m) && m.master == 40 &&
       m.count == 1 && m.layer[0].level == 10);
    OK(parse("Night|a.flac:10|volume=40", &m) && m.master == 40 &&
       m.count == 1);
    /* bad ones ignored (100), past the most the most */
    OK(parse("N|volume=|a.flac:1", &m) && m.master == MX_LEVEL_MAX &&
       m.count == 1);
    OK(parse("N|volume=x|a.flac:1", &m) && m.master == MX_LEVEL_MAX);
    OK(parse("N|volume=50x|a.flac:1", &m) && m.master == MX_LEVEL_MAX);
    OK(parse("N|volume=250", &m) && m.master == MX_LEVEL_MAX);
    OK(parse("N|volume=007", &m) && m.master == 7);
    /* a name "volume=5" is the name; a layer with ':' is a layer */
    OK(parse("volume=5|a.flac:1", &m) && !strcmp(m.name, "volume=5") &&
       m.master == MX_LEVEL_MAX);
    OK(parse("N|volume=5.flac:20", &m) && m.count == 1 &&
       !strcmp(m.layer[0].file, "volume=5.flac") &&
       m.master == MX_LEVEL_MAX);
    /* a file named so, escaped, round-trips as a layer */
    m = mix("N", 1, "volume=5", 20);
    OK(round_trip(&m));
    /* the longest line, with the field, fits MX_LINE */
    m = mix("", 0);
    memset(m.name, '|', sizeof(m.name) - 1);
    m.count = QUAVER_MIX_MAX_LAYERS;
    m.master = 100 - 1;
    for (int i = 0; i < m.count; i++)
    {
        memset(m.layer[i].file, '#', sizeof(m.layer[i].file) - 1);
        m.layer[i].level = MX_LEVEL_MAX;
    }
    OK(mx_format(&m, line, sizeof(line)));
}

static void names(void)
{
    OK(mx_same_name("Rain", "rain"));
    OK(mx_same_name("RAIN night", "rain NIGHT"));
    OK(!mx_same_name("Rain", "Rain "));
    OK(!mx_same_name("Rain", "Rai"));
    OK(mx_same_name("", ""));
    OK(!mx_same_name("Café", "CAFÉ"));  /* ASCII case only */
}

int main(void)
{
    format();
    round_trips();
    parsing();
    truncation();
    volume();
    names();
    printf(failed ? "%d FAILED\n" : "all passed\n", failed);
    return failed != 0;
}
