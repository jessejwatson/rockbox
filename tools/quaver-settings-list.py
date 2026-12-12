#!/usr/bin/env python3
# Quaver: list the settings a Rockbox build knows (apps/settings_list.c), for
# the companion, which checks `quaver settings set/import` against it.
#
# The table is full of #ifdefs, so it is run through the build's own
# preprocessor with -fdirectives-only: the #if branches are resolved for that
# target (erosqnative: the H2), and the setting macros stay unexpanded, so
# each entry can still be read as NAME(args). Writes Go source:
#
#   companion/internal/devsettings/stock_gen.go
#
# with one entry per setting: its config file name, kind and, where the
# source says, its legal values or range. Re-running on the same tree gives
# the same file.
#
# Usage: tools/quaver-settings-list.py [build dir]   (default build-erosq,
#        a configured erosqnative build: tools/configure --target=erosqnative)
# SPDX-License-Identifier: GPL-2.0-or-later
import os
import re
import shlex
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(ROOT, 'companion', 'internal', 'devsettings', 'stock_gen.go')

# macro: (index of the name argument, kind, index of the cfg values or None)
MACROS = {
    'SOUND_SETTING': (3, 'int', None),
    'SYSTEM_STATUS_SOUND': (3, 'int', None),
    'BOOL_SETTING': (4, 'choice', 5),
    'OFFON_SETTING': (4, 'choice', 'off,on'),
    'SYSTEM_STATUS_TEXT_SETTING': (1, 'text', None),
    'TEXT_SETTING': (2, 'text', None),
    'DIRECTORY_SETTING': (3, 'text', None),
    'CHOICE_SETTING': (4, 'choice', 5),
    'STRINGCHOICE_SETTING': (4, 'choice', 5),
    'INT_SETTING': (4, 'int', None),
    'INT_SETTING_NOWRAP': (4, 'int', None),
    'TABLE_SETTING': (4, 'table', 5),
    'TABLE_SETTING_LIST': (4, 'table', 5),
    'CUSTOM_SETTING': (4, 'custom', None),
    'VIEWPORT_SETTING': (1, 'text', None),
    'EQ_BAND': (1, 'custom', None),
    'EQ_BAND_OLD': (1, 'custom', None),
    # resume state (IDX, CRC, ...) is not a setting; pitch and speed are
    'SYSTEM_STATUS': (3, 'int', None),
}


def preprocess(build):
    """settings_list.c, #ifs resolved for the build's target, macros kept."""
    flags = subprocess.run(
        ['make', '-s', '--no-print-directory', '-C', build,
         '--eval', 'qv-ppflags: ; @echo $(CC) $(PPCFLAGS)', 'qv-ppflags'],
        check=True, capture_output=True, text=True).stdout.strip().splitlines()[-1]
    cmd = shlex.split(flags) + ['-E', '-dD', '-fdirectives-only',
                                os.path.join(ROOT, 'apps', 'settings_list.c')]
    return subprocess.run(cmd, check=True, capture_output=True, text=True).stdout


def defines(text):
    """Object-like #defines and string constants (off_on, QUAVER_*)."""
    out = {}
    for m in re.finditer(r'^#define (\w+)[ \t]+(.+)$', text, re.M):
        out[m.group(1)] = m.group(2).strip()
    # and string constants: static const char off_on[] = "off,on";
    for m in re.finditer(r'^\s*static\s+const\s+char\s+(\w+)\s*\[\s*\]\s*=\s*("(?:[^"\\]|\\.)*")\s*;', text, re.M):
        out[m.group(1)] = m.group(2)
    return out


def own_part(text):
    """The lines that come from settings_list.c itself, the settings[] array."""
    keep, mine = [], False
    for line in text.split('\n'):
        m = re.match(r'^# \d+ "([^"]+)"', line)
        if m:
            mine = m.group(1).endswith('apps/settings_list.c')
            continue
        if mine and not line.startswith('#'):
            keep.append(line)
    src = '\n'.join(keep)
    src = re.sub(r'/\*.*?\*/', ' ', src, flags=re.S)
    src = re.sub(r'//[^\n]*', ' ', src)
    start = src.index('const struct settings_list settings[] =')
    return src[src.index('{', start) + 1:]


def split_args(s, i):
    """Arguments of the call whose '(' is at s[i]; returns (args, end)."""
    depth, args, cur, j = 0, [], '', i
    while j < len(s):
        c = s[j]
        if c == '"':
            k = j + 1
            while s[k] != '"':
                k += 2 if s[k] == '\\' else 1
            cur += s[j:k + 1]
            j = k + 1
            continue
        if c in '([{':
            depth += 1
            if depth == 1:
                j += 1
                continue
        elif c in ')]}':
            depth -= 1
            if depth == 0:
                args.append(cur.strip())
                return args, j + 1
        elif c == ',' and depth == 1:
            args.append(cur.strip())
            cur = ''
            j += 1
            continue
        cur += c
        j += 1
    raise ValueError('unbalanced call')


def string(arg, defs, depth=0):
    """A C string argument (literal, concatenation or #define), or None."""
    arg = arg.strip()
    if depth < 5 and re.fullmatch(r'\w+', arg) and arg in defs:
        return string(defs[arg], defs, depth + 1)
    parts = re.findall(r'"((?:[^"\\]|\\.)*)"', arg)
    if not parts or re.sub(r'"((?:[^"\\]|\\.)*)"', '', arg).strip():
        return None
    return ''.join(parts)


def number(arg, defs, depth=0):
    """A small integer expression, after #defines, or None."""
    expr = arg
    for _ in range(5):
        new = re.sub(r'\b[A-Za-z_]\w*\b', lambda m: '(%s)' % defs[m.group(0)] if m.group(0) in defs else m.group(0), expr)
        if new == expr:
            break
        expr = new
    if not re.fullmatch(r'[\d\s()+\-*/]+', expr):
        return None
    try:
        return int(eval(expr.replace('/', '//'), {'__builtins__': {}}))
    except Exception:
        return None


def entries(body, defs):
    out, i = [], 0
    while True:
        m = re.compile(r'(\b[A-Z_]+\b)\s*\(|\{').search(body, i)
        if not m:
            return out
        if m.group(0) == '{':          # a raw struct entry
            args, i = split_args(body, m.start())
            name = string(args[4], defs) if len(args) > 4 else None
            if name:
                fl = args[0]
                kind = 'rgb' if 'F_RGB' in fl else 'int' if 'F_INT_SETTING' in fl or 'F_T_INT' in fl else 'text'
                out.append({'name': name, 'kind': kind})
            continue
        macro = m.group(1)
        args, i = split_args(body, m.end() - 1)
        if macro not in MACROS:
            continue
        ni, kind, vi = MACROS[macro]
        if macro == 'SYSTEM_STATUS' and 'F_SOUNDSETTING' not in args[0]:
            continue
        name = string(args[ni], defs)
        if not name:
            continue
        e = {'name': name, 'kind': kind}
        if vi is not None:
            vals = vi if isinstance(vi, str) and ',' in vi else string(args[vi], defs)
            if vals:
                e['values'] = vals.split(',')
            elif kind == 'choice':
                e['kind'] = 'int'
        if kind == 'int' and macro.startswith('INT_SETTING'):
            lo, hi, step = (number(args[k], defs) for k in (6, 7, 8))
            if None not in (lo, hi, step):
                e['min'], e['max'], e['step'] = min(lo, hi), max(lo, hi), abs(step)
        out.append(e)


def go(es):
    lines = [
        '// Code generated by tools/quaver-settings-list.py from apps/settings_list.c',
        '// (erosqnative); DO NOT EDIT.',
        '',
        '// SPDX-License-Identifier: GPL-2.0-or-later',
        '',
        'package devsettings',
        '',
        '// stock is every setting the firmware reads from a .cfg file.',
        'var stock = []Spec{',
    ]
    for e in es:
        f = ['Name: %s' % gostr(e['name']), 'Kind: %s' % {'choice': 'KindChoice', 'int': 'KindInt', 'table': 'KindTable',
                                                         'text': 'KindText', 'rgb': 'KindRGB', 'custom': 'KindCustom'}[e['kind']]]
        if 'values' in e:
            f.append('Values: []string{%s}' % ', '.join(gostr(v) for v in e['values']))
        if 'min' in e:
            f.append('Min: %d, Max: %d, Step: %d' % (e['min'], e['max'], e['step']))
        lines.append('\t{%s},' % ', '.join(f))
    lines.append('}')
    return '\n'.join(lines) + '\n'


def gostr(s):
    return '"' + s.replace('\\', '\\\\').replace('"', '\\"') + '"'


def main():
    build = sys.argv[1] if len(sys.argv) > 1 else os.path.join(ROOT, 'build-erosq')
    text = preprocess(os.path.abspath(build))
    defs = defines(text)
    es = entries(own_part(text), defs)
    seen, uniq = set(), []
    for e in es:
        if e['name'] not in seen:
            seen.add(e['name'])
            uniq.append(e)
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with open(OUT, 'w') as f:
        f.write(go(uniq))
    print('%s: %d settings' % (os.path.relpath(OUT, ROOT), len(uniq)))


if __name__ == '__main__':
    main()
