#!/usr/bin/env python3
"""Run the same admin write scenario against a Halo admin API. usage: actions.py BASE OUT.json"""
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
            raw = r.read().decode()
            status = r.status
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

V1 = "# 标题\n\n第一段 **粗体**\n\n```go\nfmt.Println(1)\n```\n"
H1 = '<h1 id="标题">标题</h1>\n<p>第一段 <strong>粗体</strong></p>\n<pre><code class="language-go">fmt.Println(1)\n</code></pre>\n'
V2 = V1 + "\n新增一行 😀\n\n- 列表\n- 列表二\n"
H2 = H1 + "<p>新增一行 😀</p>\n<ul>\n<li>列表</li>\n<li>列表二</li>\n</ul>\n"
V3 = V2.replace("第一段", "改过的第一段") + "\r\nCRLF 行\n"
H3 = H2.replace("第一段", "改过的第一段") + "<p>CRLF 行</p>\n"

# 1. create draft, save twice, publish via full PUT
p = call("POST", "/posts", {"title": "差分测试 A", "originalContent": V1, "content": H1, "keepRaw": True})
pid = p["id"]
call("PUT", f"/posts/{pid}", {"title": "差分测试 A", "originalContent": V1 + "x", "content": H1 + "<p>x</p>", "keepRaw": True,
                             "status": "DRAFT", "tagIds": [1], "categoryIds": [1],
                             "metas": [{"key": "k1", "value": "v1"}, {"key": "", "value": "skip"}]})
call("PUT", f"/posts/{pid}", {"title": "差分测试 A", "slug": "diff-a", "originalContent": V1, "content": H1, "keepRaw": True,
                             "status": "PUBLISHED", "summary": "摘要", "tagIds": [1], "categoryIds": [1, 999],
                             "metas": [{"key": "k1", "value": "v1"}]})
# 2. draft-content v2 twice, then publish by status endpoint
call("PUT", f"/posts/{pid}/status/draft/content", {"originalContent": V2, "content": H2, "keepRaw": True})
call("PUT", f"/posts/{pid}/status/draft/content", {"originalContent": V2 + "y", "content": H2 + "<p>y</p>", "keepRaw": True})
call("GET", f"/posts/{pid}")
call("PUT", f"/posts/{pid}/status/PUBLISHED")
# 3. v3 via full PUT with INTIMATE, then recycle and restore
call("PUT", f"/posts/{pid}", {"title": "差分测试 A 改名", "slug": "diff-a", "originalContent": V3, "content": H3, "keepRaw": True,
                             "status": "INTIMATE", "password": "pw", "tagIds": [], "categoryIds": [1]})
call("PUT", f"/posts/{pid}/status/RECYCLE")
call("PUT", f"/posts/{pid}/status/draft/content", {"originalContent": V3 + "z", "content": H3 + "<p>z</p>", "keepRaw": True})
call("PUT", f"/posts/status/DRAFT", [pid])
call("GET", f"/posts/{pid}")

# 4. second post: create published directly, then delete permanently
q = call("POST", "/posts", {"title": "差分测试 B", "originalContent": "b", "content": "<p>b</p>", "keepRaw": True,
                            "status": "PUBLISHED", "categoryIds": [1]})
call("DELETE", f"/posts/{q['id']}")
# duplicate slug must fail
call("POST", "/posts", {"title": "dup", "slug": "diff-a", "originalContent": "", "content": "", "keepRaw": True}, expect=400)

# 5. sheet: create, publish by full PUT, draft edit, status endpoint publish (legacy does not publish content)
s = call("POST", "/sheets", {"title": "差分页面", "originalContent": V1, "content": H1, "keepRaw": True})
sid = s["id"]
call("PUT", f"/sheets/{sid}", {"title": "差分页面", "originalContent": V1, "content": H1, "keepRaw": True, "status": "PUBLISHED",
                              "metas": [{"key": "sk", "value": "sv"}]})
call("PUT", f"/sheets/{sid}/status/draft/content", {"originalContent": V2, "content": H2, "keepRaw": True})
call("PUT", f"/sheets/{sid}/DRAFT")
call("PUT", f"/sheets/{sid}/PUBLISHED")
call("GET", f"/sheets/{sid}")

json.dump({"post": pid, "deleted": q["id"], "sheet": sid, "log": log}, open(OUT, "w"), ensure_ascii=False, indent=1)
print(f"post={pid} deleted={q['id']} sheet={sid} calls={len(log)}")

# 6. visible post with password saved as PUBLISHED becomes INTIMATE (legacy PostRefreshStatusListener)
r = call("POST", "/posts", {"title": "差分测试 C", "originalContent": "c", "content": "<p>c</p>", "keepRaw": True,
                            "status": "PUBLISHED", "password": "pw2"})
call("PUT", f"/posts/{r['id']}", {"title": "差分测试 C", "slug": r["slug"], "originalContent": "c2", "content": "<p>c2</p>",
                                 "keepRaw": True, "status": "PUBLISHED", "password": ""})
call("PUT", f"/posts/{r['id']}", {"title": "差分测试 C", "slug": r["slug"], "originalContent": "c2", "content": "<p>c2</p>",
                                 "keepRaw": True, "status": "PUBLISHED"})
call("PUT", f"/posts/{pid}/status/PUBLISHED")
print(f"extra post={r['id']}")
