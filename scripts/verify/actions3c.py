#!/usr/bin/env python3
"""Admin write scenario for categories, tags, menus, links, options, theme settings, profile.
usage: actions3c.py BASE OUT.json"""
import json
import os
import sys
import urllib.request

BASE, OUT = sys.argv[1], sys.argv[2]
# admin credentials of the disposable test database
ADMIN_USER = os.environ.get("HALO_TEST_ADMIN_USER", "root")
ADMIN_PW = os.environ["HALO_TEST_ADMIN_PASSWORD"]
TOKEN = None
log = []


def call(method, path, body=None, expect=200):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(BASE + "/api/admin" + path, data=data, method=method,
                                 headers={"Content-Type": "application/json", **({"Admin-Authorization": TOKEN} if TOKEN else {})})
    try:
        with urllib.request.urlopen(req) as r:
            raw, status = r.read().decode(), r.status
    except urllib.error.HTTPError as e:
        raw, status = e.read().decode(), e.code
    try:
        res = json.loads(raw)
    except ValueError:
        res = raw
    log.append({"m": method, "path": path, "status": status, "res": res})
    if status != expect:
        print(f"!! {method} {path} -> {status} {raw[:300]}", file=sys.stderr)
    return res.get("data") if isinstance(res, dict) else res


TOKEN = call("POST", "/login", {"username": ADMIN_USER, "password": ADMIN_PW, "authcode": None})["access_token"]

# categories: create root + child, duplicate name, update, private child, delete parent
c1 = call("POST", "/categories", {"name": "差分分类", "slug": "", "description": "d", "parentId": 0, "priority": 3})
c2 = call("POST", "/categories", {"name": "子分类 X", "slug": "Child X!", "parentId": c1["id"], "password": "sec"})
call("POST", "/categories", {"name": "差分分类"}, expect=400)
call("PUT", f"/categories/{c1['id']}", {"name": "差分分类改", "slug": "diff-cat", "description": "", "parentId": 0, "priority": 1, "thumbnail": "t"})
call("PUT", "/categories/batch", [{"id": c1["id"], "name": "差分分类改", "slug": "diff-cat", "parentId": 0, "priority": 5}])
# a published post in the private child becomes INTIMATE; removing the password makes it PUBLISHED again
p = call("POST", "/posts", {"title": "分类状态测试", "originalContent": "x", "content": "<p>x</p>", "keepRaw": True,
                            "status": "PUBLISHED", "categoryIds": [c2["id"]]})
call("PUT", f"/categories/{c2['id']}", {"name": "子分类 X", "slug": "child-x", "parentId": c1["id"], "password": ""})
call("PUT", f"/categories/{c2['id']}", {"name": "子分类 X", "slug": "child-x", "parentId": c1["id"], "password": "again"})
call("DELETE", f"/categories/{c1['id']}")

# tags (legacy cannot insert tags on this schema: tags.slug_name is NOT NULL and Java writes null)
TAGS = "--tags" in sys.argv
t1 = t2 = {"id": 0}
if TAGS:
    t1 = call("POST", "/tags", {"name": "差分标签", "slug": "", "color": "#fff", "thumbnail": ""})
    call("POST", "/tags", {"name": "other", "slug": t1["slug"]}, expect=400)
    call("PUT", f"/tags/{t1['id']}", {"name": "差分标签改", "slug": "diff-tag", "color": "#000"})
    t2 = call("POST", "/tags", {"name": "待删标签"})
    call("DELETE", f"/tags/{t2['id']}")

# menus
m1 = call("POST", "/menus", {"name": "差分菜单", "url": "/x", "target": "_blank", "priority": 9, "parentId": 0, "team": "", "icon": ""})
m2 = call("POST", "/menus", {"name": "子菜单", "url": "/y", "parentId": m1["id"], "team": ""})
call("PUT", f"/menus/{m1['id']}", {"name": "差分菜单改", "url": "/x2", "target": "_self", "priority": 8, "parentId": 0, "team": "t", "icon": "i"})
call("PUT", "/menus/batch", [{"id": m2["id"], "name": "子菜单改", "url": "/y2", "parentId": m1["id"], "priority": 2, "team": "t"}])
call("DELETE", f"/menus/{m1['id']}")

# links
l1 = call("POST", "/links", {"name": "差分友链", "url": "https://example.com", "logo": "", "description": "desc", "team": "", "priority": 1})
call("POST", "/links", {"name": "差分友链", "url": "https://other.example"}, expect=400)
call("PUT", f"/links/{l1['id']}", {"name": "差分友链改", "url": "https://example.org", "description": "", "team": "t", "priority": 2})
l2 = call("POST", "/links", {"name": "删", "url": "https://del.example"})
call("DELETE", f"/links/{l2['id']}")

# options and theme settings
call("POST", "/options/map_view/saving", {"blog_title": "Test Blog 差分", "post_index_page_size": 7, "comment_new_need_check": False,
                                          "seo_keywords": "a,b", "new_custom_key": "v"})
call("POST", "/themes/activation/settings", {"rss": True, "scrollbar": "#123456", "twitter": "", "custom": "a{}"})
call("GET", "/options/map_view")
call("GET", "/themes/activation/settings")

# profile and password
call("PUT", "/users/profiles", {"username": "root", "nickname": "Test Blog 差分", "email": "x@example.com", "avatar": "/a.png", "description": "d"})
call("PUT", "/users/profiles/password", {"oldPassword": "wrong", "newPassword": ADMIN_PW + "x"}, expect=400)
call("PUT", "/users/profiles/password", {"oldPassword": ADMIN_PW, "newPassword": ADMIN_PW}, expect=400)
call("PUT", "/users/profiles/password", {"oldPassword": ADMIN_PW, "newPassword": ADMIN_PW + "-new"})

json.dump({"cats": [c1["id"], c2["id"]], "post": p["id"], "tags": [t1["id"], t2["id"]], "menus": [m1["id"], m2["id"]],
           "links": [l1["id"], l2["id"]], "log": log}, open(OUT, "w"), ensure_ascii=False, indent=1)
print(f"cats={c1['id']},{c2['id']} post={p['id']} tags={t1['id']},{t2['id']} menus={m1['id']},{m2['id']} links={l1['id']},{l2['id']} calls={len(log)}")
