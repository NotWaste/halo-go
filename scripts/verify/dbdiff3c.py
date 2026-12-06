#!/usr/bin/env python3
"""Compare config-type tables written by legacy (DB A) and halo-go (DB B). usage: dbdiff3c.py DB_A DB_B"""
import json
import os
import subprocess
import sys

# MariaDB container holding both disposable database copies
CONTAINER = os.environ.get("HALO_TEST_DB_CONTAINER", "halo-mariadb")
DB_PASSWORD = os.environ["HALO_TEST_DB_PASSWORD"]

A, B = sys.argv[1], sys.argv[2]


def q(db, cols, rest):
    sql = f"select JSON_ARRAY({cols}) from {rest}"
    out = subprocess.run(["docker", "exec", CONTAINER, "mariadb", "-uroot", "-p" + DB_PASSWORD, db, "-N", "--raw", "-e", sql],
                         capture_output=True, text=True, check=True).stdout
    return [json.loads(line) for line in out.splitlines()]


checks = {
    "categories": ("id,name,slug,slug_name,description,thumbnail,password,parent_id,priority,create_time is not null", "categories order by id"),
    "post_categories": ("post_id,category_id", "post_categories order by post_id,category_id"),
    "tags": ("id,name,slug,color,thumbnail", "tags order by id"),
    "menus": ("id,name,url,target,icon,team,parent_id,priority", "menus order by id"),
    "links": ("id,name,url,logo,description,team,priority", "links order by id"),
    "options": ("option_key,option_value,type", "options where option_key not in ('birthday') order by option_key"),
    "theme_settings": ("theme_id,setting_key,setting_value", "theme_settings order by theme_id,setting_key"),
    "users": ("id,username,nickname,email,avatar,description,mfa_type,mfa_key,left(password,4)", "users order by id"),
    "posts": ("id,status,title,slug", "posts order by id"),
}
bad = 0
for name, (cols, rest) in checks.items():
    a, b = q(A, cols, rest), q(B, cols, rest)
    if a != b:
        bad += 1
        print(f"## {name}")
        sa, sb = {json.dumps(r, ensure_ascii=False) for r in a}, {json.dumps(r, ensure_ascii=False) for r in b}
        for r in sorted(sa - sb):
            print("  legacy only:", r[:160])
        for r in sorted(sb - sa):
            print("  go only:    ", r[:160])
print(f"\n{bad} tables differ")
