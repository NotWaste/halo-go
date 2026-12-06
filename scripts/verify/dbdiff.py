#!/usr/bin/env python3
"""Compare rows written by legacy (DB A) and halo-go (DB B) for given post ids.
usage: dbdiff.py DB_A DB_B POST_ID...   (needs docker container halo-mariadb)
Timestamps are compared by presence only; patch deltas are compared by restored text."""
import json
import os
import subprocess
import sys

# MariaDB container holding both disposable database copies
CONTAINER = os.environ.get("HALO_TEST_DB_CONTAINER", "halo-mariadb")
DB_PASSWORD = os.environ["HALO_TEST_DB_PASSWORD"]

A, B, IDS = sys.argv[1], sys.argv[2], sys.argv[3:]
ids = ",".join(IDS)


def q(db, sql):
    # wrap the select list in JSON_ARRAY so text with tabs/newlines survives the CLI
    head, rest = sql.split(" from ", 1)
    cols = head[len("select "):]
    sql = f"select JSON_ARRAY({cols}) from {rest}"
    out = subprocess.run(["docker", "exec", CONTAINER, "mariadb", "-uroot", "-p" + DB_PASSWORD, db, "-N", "--raw", "-e", sql],
                         capture_output=True, text=True, check=True).stdout
    return [[None if v is None else str(v) for v in json.loads(line)] for line in out.splitlines()]


def apply(delta, base):
    lines = [] if not (base or "").strip() else base.split("\n")
    ds = sorted(json.loads(delta), key=lambda d: -d["source"]["position"])
    for d in ds:
        p, n = d["source"]["position"], len(d["source"]["lines"])
        assert lines[p:p + n] == d["source"]["lines"], "source mismatch"
        lines[p:p + n] = d["target"]["lines"]
    return "\n".join(lines)


def patches(db):
    rows = q(db, f"select id,post_id,version,status,source_id,content_diff,original_content_diff,publish_time is not null "
                 f"from content_patch_logs where post_id in ({ids}) order by post_id,version")
    base = {r[1]: r for r in rows if r[2] == "1"}
    out, idmap = [], {}
    for r in rows:
        c, o = (r[5], r[6]) if r[2] == "1" else (apply(r[5], base[r[1]][5]), apply(r[6], base[r[1]][6]))
        idmap[r[0]] = (r[1], r[2])
        out.append((r[1], r[2], r[3], r[4], c, o, r[7]))
    return out, idmap


tables = {
    "posts": f"select id,type,status,title,slug,summary,thumbnail,password,template,meta_keywords,meta_description,disallow_comment,"
             f"editor_type,top_priority,likes,visits,word_count,version,url,original_content,format_content,"
             f"create_time is not null,update_time is not null,edit_time is not null from posts where id in ({ids}) order by id",
    "post_tags": f"select post_id,tag_id from post_tags where post_id in ({ids}) order by post_id,tag_id",
    "post_categories": f"select post_id,category_id from post_categories where post_id in ({ids}) order by post_id,category_id",
    "metas": f"select type,post_id,meta_key,meta_value from metas where post_id in ({ids}) order by post_id,meta_key",
    "comments": f"select count(*) from comments where post_id in ({ids})",
}
bad = 0
for name, sql in tables.items():
    a, b = q(A, sql), q(B, sql)
    if a != b:
        bad += 1
        print(f"## {name}\n  legacy: {a}\n  go:     {b}")
pa, ia = patches(A)
pb, ib = patches(B)
if len(pa) != len(pb):
    bad += 1
    print(f"## content_patch_logs count legacy={len(pa)} go={len(pb)}")
for x, y in zip(pa, pb):
    # source_id references patch ids; map to (post, version)
    xs, ys = list(x), list(y)
    xs[3] = ia.get(x[3], x[3]); ys[3] = ib.get(y[3], y[3])
    if xs != ys:
        bad += 1
        print(f"## patch post={x[0]} v{x[1]}")
        for i, n in enumerate(["post", "version", "status", "source", "content", "original", "published"]):
            if xs[i] != ys[i]:
                print(f"   {n}: legacy={str(xs[i])[:100]!r} go={str(ys[i])[:100]!r}")
ca = q(A, f"select post_id,status,content,original_content,patch_log_id,head_patch_log_id from contents where post_id in ({ids}) order by post_id")
cb = q(B, f"select post_id,status,content,original_content,patch_log_id,head_patch_log_id from contents where post_id in ({ids}) order by post_id")
for x, y in zip(ca, cb):
    xs = x[:4] + [ia.get(x[4]), ia.get(x[5])]
    ys = y[:4] + [ib.get(y[4]), ib.get(y[5])]
    if xs != ys:
        bad += 1
        print(f"## contents post={x[0]}\n  legacy: {[str(v)[:60] for v in xs]}\n  go:     {[str(v)[:60] for v in ys]}")
if len(ca) != len(cb):
    bad += 1
    print(f"## contents count legacy={len(ca)} go={len(cb)}")
print(f"\n{bad} differences")
