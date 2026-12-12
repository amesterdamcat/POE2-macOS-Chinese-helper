# Merge the official Traditional Chinese UISettings overlay onto the English base, scope by scope,
# exactly like the game's own "inherits" would. Text-level edit: untouched parts keep their exact bytes.
import re
import xml.etree.ElementTree as ET

TAG = re.compile(r"<!--.*?-->|<\?.*?\?>|<(/?)([A-Za-z_][\w.-]*)((?:[^>\"']|\"[^\"]*\"|'[^']*')*?)(/?)>", re.S)
ID = re.compile(r'\bid="([^"]*)"')


def scan(text):
    """yields (start, end, kind, tag, id, scope_path) ; kind in open/close/leaf"""
    stack = []
    out = []
    for m in TAG.finditer(text):
        if m.group(2) is None:
            continue
        closing, tag, attrs, selfclose = m.group(1), m.group(2), m.group(3), m.group(4)
        idm = ID.search(attrs or "")
        eid = idm.group(1) if idm else None
        if closing:
            out.append((m.start(), m.end(), "close", tag, None, tuple(stack)))
            if stack:
                stack.pop()
        elif selfclose:
            out.append((m.start(), m.end(), "leaf", tag, eid, tuple(stack)))
        else:
            out.append((m.start(), m.end(), "open", tag, eid, tuple(stack)))
            stack.append((tag, eid))
    return out


def scope_key(path):
    # drop the root <Props id="PathOfExile"> so both files share the same keys
    return tuple(p for p in path[1:])


def merge(en, tw):
    en_items = scan(en)
    tw_items = scan(tw)
    # overlay leaves by (scope, tag, id)
    tw_leaf = {}
    tw_order = {}
    for s, e, kind, tag, eid, path in tw_items:
        if kind == "leaf" and eid is not None:
            k = (scope_key(path), tag, eid)
            tw_leaf[k] = tw[s:e]
            tw_order.setdefault(scope_key(path), []).append(k)
    used = set()
    edits = []  # (start, end, replacement)
    # replace existing leaves in en
    seen_en = set()
    for s, e, kind, tag, eid, path in en_items:
        if kind == "leaf" and eid is not None:
            k = (scope_key(path), tag, eid)
            seen_en.add(k)
            if k in tw_leaf:
                edits.append((s, e, tw_leaf[k])); used.add(k)
    # leaves that exist only in tw: insert before the closing tag of the matching scope
    missing = {}
    for sc, keys in tw_order.items():
        for k in keys:
            if k not in seen_en and k not in used:
                missing.setdefault(sc, []).append(tw_leaf[k]); used.add(k)
    for s, e, kind, tag, eid, path in en_items:
        if kind == "close":
            # path here is the stack *including* the scope being closed
            sc = scope_key(path)
            if sc in missing:
                ins = "".join("\t" + x + "\r\n" for x in missing.pop(sc))
                edits.append((s, s, ins))
    unplaced = sum(len(v) for v in missing.values())
    out = []
    pos = 0
    for s, e, rep in sorted(edits, key=lambda x: (x[0], x[1])):
        out.append(en[pos:s]); out.append(rep); pos = e
    out.append(en[pos:])
    return "".join(out), len([x for x in edits if x[0] != x[1]]), sum(1 for x in edits if x[0] == x[1]), unplaced


def validate(text):
    """returns list of problems: XML must parse; every Font inherits target must be defined in scope or ancestors"""
    problems = []
    try:
        ET.fromstring(text.lstrip("﻿").split("?>", 1)[1] if text.lstrip("﻿").startswith("<?xml") else text)
    except ET.ParseError as ex:
        problems.append("xml parse error: %s" % ex)
        return problems
    # Game rule (learned from the crash): a Font may only inherit from a Font of the SAME scope.
    # Strict mode also requires the target to be defined earlier in that scope.
    items = scan(text)
    first_pos = {}
    for s, e, kind, tag, eid, path in items:
        if tag == "Font" and kind == "leaf" and eid:
            first_pos.setdefault((path, eid), s)
    for s, e, kind, tag, eid, path in items:
        if tag == "Font" and kind == "leaf":
            m = re.search(r'\binherits="([^"]*)"', text[s:e])
            if not m:
                continue
            target = m.group(1)
            where = "/".join(str(p[1]) for p in path)
            if (path, target) not in first_pos:
                problems.append("Font '%s' in %s inherits '%s' not defined in the same scope" % (eid, where, target))
            elif first_pos[(path, target)] > s:
                problems.append("Font '%s' in %s inherits '%s' defined later (order)" % (eid, where, target))
    return problems
