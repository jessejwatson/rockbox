/***************************************************************************
 * quaver (B1-T68): the ESV audio Bible. /Bible/<NN> <Book>/<Book> <CCC>.mp3,
 * written by the companion (B1-T67).
 ***************************************************************************/
#include <stdio.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "dir.h"
#include "root_menu.h"
#include "splash.h"
#include "quaver.h"

#ifdef QUAVER

/* -1: not looked yet (boot, or after USB) */
static signed char bible_have = -1;

static bool is_chapter_file(const char *name)
{
    size_t n = strlen(name);
    return n > 4 && !strcasecmp(name + n - 4, ".mp3");
}

static bool book_has_chapter(const char *book)
{
    char path[MAX_PATH];
    snprintf(path, sizeof path, QUAVER_BIBLE_DIR "/%s", book);
    DIR *d = opendir(path);
    if (!d)
        return false;
    bool found = false;
    struct dirent *e;
    while (!found && (e = readdir(d)))
        found = is_chapter_file((const char *)e->d_name);
    closedir(d);
    return found;
}

bool quaver_bible_available(void)
{
    if (bible_have >= 0)
        return bible_have;
    bool found = false;
    DIR *d = opendir(QUAVER_BIBLE_DIR);
    if (d)
    {
        struct dirent *e;
        while (!found && (e = readdir(d)))
        {
            const char *n = (const char *)e->d_name;
            struct dirinfo info = dir_get_info(d, e);
            if ((info.attribute & ATTR_DIRECTORY) &&
                n[0] >= '0' && n[0] <= '9' && n[1] >= '0' && n[1] <= '9' &&
                n[2] == ' ')
                found = book_has_chapter(n);
        }
        closedir(d);
    }
    bible_have = found;
    return found;
}

/* after USB: a sync may have added or removed /Bible */
void quaver_bible_after_usb(void)
{
    bible_have = -1;
}

int quaver_bible_open(void)
{
    /* B1-T68: the page comes next; this is the early stub for Home */
    splash(HZ, "Bible");
    return GO_TO_PREVIOUS;
}

#endif /* QUAVER */
