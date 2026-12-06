#!/usr/bin/env python3
"""Compare legacy Halo and halo-go pages semantically.

usage: compare.py LEGACY_BASE NEW_BASE PATH [PATH...]
Exits 1 if any page differs beyond the documented intentional deviations:
comment widget/links removed, generator meta differs.
"""
import difflib
import re
import sys
import urllib.error
import urllib.parse
import urllib.request
from html.parser import HTMLParser

VOID = {"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}
RAW = {"script", "style", "pre", "code", "textarea"}


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a, **k):
        return None


OPENER = urllib.request.build_opener(NoRedirect)


def fetch(url):
    xml = any(x in url for x in ("rss", "atom", "feed", "sitemap.xml", "/sitemap"))
    accept = "application/xml" if xml and not url.endswith(".html") else "text/html"
    req = urllib.request.Request(url, headers={"Accept": accept})
    try:
        with OPENER.open(req, timeout=15) as r:
            return r.status, r.headers.get("Content-Type", ""), r.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return e.code, e.headers.get("Content-Type", ""), e.read().decode("utf-8", "replace")


XML_IGNORE = {"generator"}


def xml_tokens(text):
    import xml.etree.ElementTree as ET
    out = []

    def walk(el, depth):
        tag = el.tag.split("}")[-1]
        if tag in XML_IGNORE:
            return
        attrs = " ".join(f"{k}={v}" for k, v in sorted(el.attrib.items()))
        out.append(f"{'  ' * depth}<{tag} {attrs}>")
        # JVM zone abbreviation depends on the host (SGT/CST are both +08:00).
        t = re.sub(r" (SGT|CST)$", " +08", (el.text or "").strip())
        if t:
            out.append(f"{'  ' * depth}#{' '.join(t.split())}")
        for ch in el:
            walk(ch, depth + 1)

    walk(ET.fromstring(text.encode()), 0)
    return out


def dropped(tag, a):
    return (
        a.get("id") == "comment_widget"
        or (tag == "a" and (a.get("href") or "").endswith("#comment_widget"))
        or (tag == "i" and a.get("class") == "fa fa-comment-o")
        or (tag == "meta" and a.get("name") == "generator")
    )


class Tokens(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.out, self.skip, self.raw = [], 0, None

    def handle_starttag(self, tag, attrs):
        a = {k: v or "" for k, v in attrs}
        if self.skip or dropped(tag, a):
            if tag not in VOID:
                self.skip += 1
            return
        parts = []
        for k, v in sorted(a.items()):
            if k in ("href", "src", "action"):
                v = urllib.parse.unquote(v.strip())
            elif k == "style":
                v = v.replace(" ", "").rstrip(";")
            parts.append(f"{k}={v}")
        self.out.append(f"<{tag} {' '.join(parts)}>")
        if tag in RAW:
            self.raw = tag

    def handle_startendtag(self, tag, attrs):
        self.handle_starttag(tag, attrs)
        if tag not in VOID:
            self.handle_endtag(tag)

    def handle_endtag(self, tag):
        if self.skip:
            if tag not in VOID:
                self.skip -= 1
            return
        if tag in VOID:
            return
        self.out.append(f"</{tag}>")
        if tag == self.raw:
            self.raw = None

    def handle_data(self, data):
        if self.skip:
            return
        if self.raw in ("pre", "code", "textarea"):
            text = data
        elif self.raw:
            text = "".join(data.split())
        else:
            text = " ".join(data.split())
        if text:
            self.out.append("#" + text)


def tokens(html):
    p = Tokens()
    p.feed(html)
    p.close()
    return p.out


def main():
    if len(sys.argv) < 4:
        sys.exit(__doc__)
    legacy, new, paths = sys.argv[1], sys.argv[2], sys.argv[3:]
    failed = 0
    for path in paths:
        sa, ta, ha = fetch(legacy + path)
        sb, tb, hb = fetch(new + path)
        if sa != sb:
            print(f"STATUS {path}: legacy={sa} go={sb}")
            failed += 1
            continue
        if 300 <= sa < 400:
            print(f"OK   {path} ({sa})")
            continue
        tok = xml_tokens if "xml" in ta and "xml" in tb else tokens
        d = list(difflib.unified_diff(tok(ha), tok(hb), "legacy", "go", n=2, lineterm=""))
        if d:
            failed += 1
            print(f"DIFF {path} ({sa})")
            print("\n".join(d[:80]))
        else:
            print(f"OK   {path} ({sa})")
    print(f"\n{len(paths) - failed}/{len(paths)} identical")
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
