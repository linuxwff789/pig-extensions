#!/data/data/com.termux/files/usr/bin/bash
# fetch — 网页抓取路由: 本地 curl → obscura stealth 无头浏览器 → DeepSeek read_url
# PiG fetch 插件内嵌脚本（源 ~/bin/fetch）。2026-12-24 改进：内容缓存 id/分页/查找、搜索缓存、--with-content、GitHub raw/克隆、
#                  --check 证据引用、默认输出截断省 token
# 用法见 fetch -h
set -uo pipefail

UA='Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36'
PLUGIN_DIR="${FETCH_PLUGIN_DIR:-$HOME/.pig/state/fetch-plugin}"
CACHE_DIR="${FETCH_CACHE_DIR:-$HOME/.cache/fetch}"
# obscura 查找顺序：显式环境变量 → 插件自带 → 旧开发路径
OB_DIR=""
for d in "${FETCH_OBSCURA_DIR:-}" "$PLUGIN_DIR/obscura" "$HOME/opt/obscura" "$HOME/tmp/ob-stealth" "$HOME/tmp/ob-final2"; do
  [ -n "$d" ] && [ -x "$d/obscura" ] && { OB_DIR="$d"; break; }
done
OB_STEALTH="$OB_DIR/obscura"
OB_PLAIN="$OB_DIR/obscura"
ENDPOINTS="$HOME/.pig/agent/custom-endpoints.json"

MODE=auto
QUESTION=""
SEARCH_Q=""
OUTFILE=""
NO_CACHE=0
TO=60
DUMP=markdown
KEY=""
ID=""
OFFSET=0
LIMIT=0
FIND=""
MAX_OUT="${FETCH_MAX_CHARS:-16000}"
RESULTS=8
WITH_CONTENT=0
CHECK=""
TTL="${FETCH_TTL:-21600}"
MAX_ENTRIES="${FETCH_MAX_ENTRIES:-128}"
MAX_BYTES="${FETCH_MAX_BYTES:-134217728}"

CUR_ID=""
CUR_LANE=""
CUR_TEXT=""

log() { printf '[fetch] %s\n' "$*" >&2; }
die() { printf 'fetch: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
fetch — 网页抓取路由 (curl → obscura stealth → DeepSeek read_url)

  抓取:
    fetch URL [URL...]                自动选路抓正文
    fetch --lane curl|browser|deepseek URL
    fetch --ask "问题" URL            让 DeepSeek 读该页并回答
    fetch --search "查询"             用 DeepSeek web_search 搜索（缓存 + 去重）
    fetch --search "查询" --with-content   搜索并抓前 3 条结果正文
    fetch --check "断言" [URL...]     收集逐句证据（无 URL 时先搜索取前 5 个来源）
    fetch --id ID [--offset N] [--limit N] [--find 词]   读取/分页/查找已缓存内容

  选项:
    -o FILE          写入完整文件（不受输出截断影响）
    --dump text|markdown|html|links  输出格式（默认 markdown）
    --timeout N      单页超时秒数（默认 60）
    --results N      搜索返回条数（默认 8）
    --max-chars N    标准输出上限字符数（默认 16000；0=不限）
    --full           等价于 --max-chars 0
    --no-cache       忽略缓存（缓存 TTL 6h，位于 ~/.cache/fetch）
    --find 词        抓取后过滤显示匹配行 ±1 行（带行号）
    --offset N       从第 N 字符开始显示/续读
    --limit N        最多显示 N 字符
    -h, --help       本帮助

  缓存: 每次抓取/搜索都会生成 id（stderr 提示）。完整内容在缓存里，
        输出被截断时用 fetch --id <id> --offset <n> 续读。

  已知读不到（自动跳过）:
    知乎 / Reddit / Medium / ArsTechnica / Reuters —— 登录墙或机房 IP 封禁
    Google/Bing/DDG/Brave/Mojeek 搜索页 —— 验证码，请用 --search
EOF
}

# ---------- 域名策略 ----------
domain_of() { python3 -c 'import sys,urllib.parse as u;print((u.urlparse(sys.argv[1]).hostname or "").lower())' "$1" 2>/dev/null; }

is_hard_blocked() {
  case "$1" in
    *zhihu.com|*zhihu.cn) return 0 ;;
    *reddit.com|*redd.it) return 0 ;;
    *medium.com) return 0 ;;
    *arstechnica.com) return 0 ;;
    *reuters.com) return 0 ;;
    *) return 1 ;;
  esac
}

is_search_engine() {
  case "$1" in
    *google.*|*bing.com|*duckduckgo.com|*brave.com|*mojeek.com|*yandex.*|*baidu.com) return 0 ;;
    *) return 1 ;;
  esac
}

prefer_deepseek() {
  case "$1" in
    *weibo.com|*weibo.cn|*taobao.com|*tmall.com|*jd.com|*douban.com|*jianshu.com|\
    *36kr.com|*sspai.com|*apple.com|*mozilla.org|*sciencedirect.com|*sohu.com|*163.com|*qq.com)
      return 0 ;;
    *) return 1 ;;
  esac
}

# ---------- 内容存储 / 缓存 ----------
store_id() { printf '%s' "$1" | sha1sum | cut -d' ' -f1; }
url_key() { printf 'url|%s|%s|%s' "$1" "${2:-}" "$DUMP"; }

store_fresh() {
  local f="$CACHE_DIR/$1"
  [ -f "$f" ] || return 1
  local age=$(( $(date +%s) - $(stat -c %Y "$f" 2>/dev/null || echo 0) ))
  [ "$age" -lt "$TTL" ]
}

# store_write <key> <meta-json>   (stdin = content) → echo full id
store_write() {
  local key="$1" meta="${2:-}" id
  id=$(store_id "$key")
  mkdir -p "$CACHE_DIR"
  local f="$CACHE_DIR/$id"
  cat > "$f"
  META="$meta" python3 - "$f.json" "$id" <<'PY'
import json, os, sys, time
p, i = sys.argv[1], sys.argv[2]
try:
    m = json.loads(os.environ.get("META") or "{}")
except Exception:
    m = {}
if not isinstance(m, dict):
    m = {}
m.update({"id": i, "created": int(time.time())})
try:
    with open(p, "w", encoding="utf-8") as fh:
        json.dump(m, fh, ensure_ascii=False)
except OSError:
    pass
PY
  prune_cache
  printf '%s' "$id"
}

prune_cache() {
  python3 - "$CACHE_DIR" "$MAX_ENTRIES" "$MAX_BYTES" "$TTL" <<'PY'
import os, sys, time
d, maxn, maxb, ttl = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4])
try:
    names = [n for n in os.listdir(d)
             if os.path.isfile(os.path.join(d, n)) and not n.endswith(".json")]
except OSError:
    sys.exit(0)
now = time.time()
items = []
for n in names:
    p = os.path.join(d, n)
    try:
        st = os.stat(p)
    except OSError:
        continue
    if now - st.st_mtime > ttl:
        for q in (p, p + ".json"):
            try: os.remove(q)
            except OSError: pass
        continue
    items.append((st.st_mtime, n, st.st_size))
items.sort(reverse=True)
total = 0
for i, (mt, n, sz) in enumerate(items):
    if i >= maxn or total + sz > maxb:
        p = os.path.join(d, n)
        for q in (p, p + ".json"):
            try: os.remove(q)
            except OSError: pass
    else:
        total += sz
PY
}

resolve_id() { # prefix → full id
  local prefix="$1"
  case "$prefix" in *[!0-9a-f]*) die "id 只能是十六进制前缀: $prefix" ;; esac
  local m
  m=$(ls -1 "$CACHE_DIR/${prefix}"* 2>/dev/null | grep -v '\.json$' | head -5)
  [ -n "$m" ] || die "找不到缓存 id: $prefix"
  local n; n=$(printf '%s\n' "$m" | wc -l | tr -d ' ')
  [ "$n" -eq 1 ] || { printf '%s\n' "$m" >&2; die "id 前缀不唯一: $prefix"; }
  basename "$m"
}

# ---------- DeepSeek key ----------
load_key() {
  [ -n "$KEY" ] && return 0
  KEY="${DEEPSEEK_API_KEY:-}"
  if [ -z "$KEY" ] && [ -f "$ENDPOINTS" ]; then
    KEY=$(ENDPOINTS="$ENDPOINTS" python3 -c '
import json, os
d = json.load(open(os.environ["ENDPOINTS"]))
print(((d.get("providers") or {}).get("deepseek") or {}).get("apiKey", "") or "")' 2>/dev/null)
  fi
  [ -n "$KEY" ] || die "找不到 DeepSeek API key（custom-endpoints.json 的 providers.deepseek.apiKey 或 \$DEEPSEEK_API_KEY）"
}

ds_post() {
  curl -sS --connect-timeout 15 --max-time 240 https://api.deepseek.com/chat/completions \
    -H 'Content-Type: application/json' -H "Authorization: Bearer $KEY" -d "$1"
}

# ---------- lane 1: 本地 curl ----------
lane_curl() {
  local url="$1" raw
  raw=$(curl -sSL --max-time "$TO" -A "$UA" \
      -H 'Accept: text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8' \
      -H 'Accept-Language: zh-CN,zh;q=0.9,en;q=0.8' \
      --compressed "$url" 2>/dev/null) || return 1
  [ -n "$raw" ] || return 1
  if [ "$DUMP" = html ]; then printf '%s\n' "$raw"; return 0; fi
  if [ "$DUMP" = links ]; then
    printf '%s' "$raw" | python3 -c '
import sys, re, html, urllib.parse as u
raw = sys.stdin.read()
base = sys.argv[1] if len(sys.argv) > 1 else ""
seen = set()
for m in re.finditer(r"(?is)<a\b[^>]*?\bhref\s*=\s*[\"\x27]([^\"\x27]+)", raw):
    href = html.unescape(m.group(1)).strip()
    if not href or href.startswith(("javascript:", "#", "mailto:")): continue
    full = u.urljoin(base, href)
    if full in seen: continue
    seen.add(full); print(full)
' "$url"; return 0; fi
  printf '%s' "$raw" | python3 -c '
import sys, re, html as H
raw = sys.stdin.read()
if raw[:5] == "%PDF-":
    print("[fetch] 检测到 PDF（当前无本地 PDF 解析器，可试 --lane deepseek）", file=sys.stderr)
    sys.exit(1)
t = re.sub(r"(?is)<(script|style|noscript|svg|iframe)[^>]*>.*?</\1>", " ", raw)
t = re.sub(r"(?s)<!--.*?-->", " ", t)
t = re.sub(r"(?i)<br\s*/?>|</(p|div|li|h[1-6]|tr|pre|blockquote)>", "\n", t)
t = re.sub(r"<[^>]+>", " ", t)
t = H.unescape(t)
t = re.sub(r"[ \t\x0b\f\r]+", " ", t)
t = re.sub(r"\n\s*\n+", "\n\n", t).strip()
low = t.lower()
hard = ("just a moment", "checking your browser", "you have been blocked", "blocked by network security",
        "select all squares", "verifying you\u2019re not a bot", "unusual traffic", "need_login",
        "please enable cookies", "access denied", "verify you are human")
if len(t) < 1200 and any(h in low for h in hard): sys.exit(2)
if len(t) < 300: sys.exit(3)
print(t)
'
}

# ---------- lane 2: obscura stealth ----------
lane_browser() {
  local url="$1"
  [ -n "$OB_DIR" ] && [ -x "$OB_STEALTH" ] || return 127
  local ldp="${OB_DIR}${PREFIX:+:$PREFIX/lib}${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
  LD_LIBRARY_PATH="$ldp" \
    timeout $((TO+25)) "$OB_STEALTH" fetch --stealth --allow-private-network \
    --user-agent "$UA" --dump "$DUMP" --timeout "$TO" "$url" 2>/dev/null | python3 -c '
import sys
t = sys.stdin.read()
low = t.lower()
bad = ("just a moment", "you have been blocked", "blocked by network security", "select all squares",
       "verifying you\u2019re not a bot", "please enable cookies", "enable javascript on your web browser",
       "\u77e5\u4e4e\uff0c\u8ba9\u6bcf\u4e00\u6b21\u70b9\u51fb\u90fd\u5145\u6ee1\u610f\u4e49")
if len(t.strip()) < 200 or (len(t) < 1500 and any(b in low for b in bad)): sys.exit(1)
print(t)
'
}

# ---------- lane 3: DeepSeek read_url ----------
lane_deepseek() {
  local url="$1" q="${2:-}" payload resp
  load_key
  payload=$(URL="$url" Q="$q" python3 -c '
import json, os
q = os.environ.get("Q") or "请把这个网页的正文完整输出：保留标题与主要段落，不要总结、不要评论、不要翻译。如果读不到就说读不到。"
print(json.dumps({"model": "deepseek-flash",
  "tools": [{"type": "deepseek_read_url"}], "max_tokens": 6000,
  "messages": [{"role": "user", "content": os.environ["URL"] + "\n\n" + q}]}, ensure_ascii=False))')
  resp=$(ds_post "$payload") || return 1
  printf '%s' "$resp" | python3 -c '
import json, sys
try: d = json.load(sys.stdin)
except Exception: sys.exit(1)
if "error" in d: print("API error:", d["error"], file=sys.stderr); sys.exit(1)
m = d["choices"][0]["message"]
codes = []
for g in (m.get("server_tool_calls") or []):
    for c in g.get("calls", []):
        e = (c.get("error") or {}).get("code")
        if e: codes.append((c.get("action", {}).get("url"), e))
txt = (m.get("content") or "").strip()
for u, e in codes:
    print(f"[deepseek] 抓取失败 {u}: {e}", file=sys.stderr)
if codes and (not txt or all(e in ("url_not_allowed", "url_not_accessible", "unavailable") for _, e in codes)):
    sys.exit(2)
if not txt: sys.exit(3)
print(txt)
'
}

# ---------- GitHub 快路径 ----------
github_clone() { # owner repo rest → stdout text; 1=fail
  local owner="$1" repo="$2" rest="${3:-}" dir branch="" sub="" commit
  dir="$CACHE_DIR/repos/${owner}__${repo}"
  mkdir -p "$CACHE_DIR/repos"
  if [[ "$rest" =~ ^/tree/([^/]+)(/(.*))?$ ]]; then
    branch="${BASH_REMATCH[1]}"; sub="${BASH_REMATCH[3]:-}"
  fi
  if [ ! -d "$dir/.git" ]; then
    if [ -n "$branch" ]; then
      GIT_TERMINAL_PROMPT=0 timeout 90 git clone --depth 1 -b "$branch" \
        "https://github.com/$owner/$repo.git" "$dir" >/dev/null 2>&1 || return 1
    else
      GIT_TERMINAL_PROMPT=0 timeout 90 git clone --depth 1 \
        "https://github.com/$owner/$repo.git" "$dir" >/dev/null 2>&1 || return 1
    fi
  fi
  commit=$(git -C "$dir" rev-parse --short HEAD 2>/dev/null || echo "?")
  local target="$dir${sub:+/$sub}"
  [ -e "$target" ] || target="$dir"
  printf '[github] 本地仓库: %s (commit %s%s)\n\n' "$dir" "$commit" "${branch:+ ref $branch}"
  printf '=== 目录%s ===\n' "${sub:+ $sub}"
  ls -1 "$target" 2>/dev/null | head -80
  printf '\n'
  local rd
  rd=$(find "$target" -maxdepth 1 -type f -iname 'README*' 2>/dev/null | head -1)
  if [ -n "$rd" ]; then
    printf '=== %s (前 4000 字符) ===\n' "$(basename "$rd")"
    head -c 4000 "$rd" 2>/dev/null
    printf '\n'
  fi
}

# ---------- 单 URL 抓取（含缓存） ----------
# 设置 CUR_ID / CUR_LANE / CUR_TEXT；返回 0 成功
fetch_url() {
  local url="$1" q="${2:-}" orig_url key id dom
  orig_url="$url"
  key=$(url_key "$orig_url" "$q")
  id=$(store_id "$key")
  if [ "$NO_CACHE" != 1 ] && store_fresh "$id"; then
    CUR_ID="$id"; CUR_LANE="cache"; CUR_TEXT=$(cat "$CACHE_DIR/$id")
    return 0
  fi
  dom=$(domain_of "$url")
  if is_hard_blocked "$dom" && [ "$MODE" != browser ] && [ "$MODE" != curl ]; then
    log "跳过：$dom 属已知硬封（登录墙/机房 IP 封禁），任何 lane 都读不到；可用 --lane browser 硬试一次"
    return 3
  fi
  if is_search_engine "$dom"; then
    log "提示：$dom 搜索页是验证码，建议 fetch --search \"关键词\""
  fi

  local fetched="" lane="" staged="" gh_out=""
  # GitHub：blob/raw → raw；issues/pull → gh；repo/tree → 本地浅克隆
  if [ "$MODE" != curl ] && [ "$dom" = github.com ]; then
    if [[ "$url" =~ ^https?://github\.com/([^/]+)/([^/]+/?) ]]; then :; fi
    local owner repo rest
    if [[ "$url" =~ ^https?://github\.com/([^/]+)/([^/]+)(/[^?#]*)? ]]; then
      owner="${BASH_REMATCH[1]}"; repo="${BASH_REMATCH[2]%.git}"; rest="${BASH_REMATCH[3]:-}"
      if [[ "$rest" =~ ^/(blob|raw)/([^/]+)/(.+) ]]; then
        url="https://raw.githubusercontent.com/$owner/$repo/${BASH_REMATCH[2]}/${BASH_REMATCH[3]}"
        log "[github] raw → $url"
      elif [[ "$rest" =~ ^/(issues|pull)/([0-9]+) ]]; then
        local kind="${BASH_REMATCH[1]}" num="${BASH_REMATCH[2]}"
        kind=$([ "$kind" = issues ] && echo issue || echo pr)
        if gh_out=$(GIT_TERMINAL_PROMPT=0 timeout 45 gh "$kind" view "$num" -R "$owner/$repo" --comments 2>/dev/null) && [ -n "$gh_out" ]; then
          fetched="$gh_out"; lane="github($kind)"
        fi
      elif [ -z "$rest" ] || [ "$rest" = "/" ] || [[ "$rest" =~ ^/tree/ ]]; then
        if gh_out=$(github_clone "$owner" "$repo" "$rest") && [ -n "$gh_out" ]; then
          fetched="$gh_out"; lane="github(clone)"
        fi
      fi
    fi
  fi
  [ -z "$url" ] && url="$orig_url"
  dom=$(domain_of "$url")

  if [ -z "$fetched" ] && [ -n "$q" ] && [ "$MODE" != curl ] && [ "$MODE" != browser ]; then
    if staged=$(lane_deepseek "$url" "$q"); then fetched="$staged"; lane="deepseek(ask)"; fi
  fi

  if [ -z "$fetched" ]; then
    case "$MODE" in
      curl)     if staged=$(lane_curl "$url"); then fetched="$staged"; lane="curl"; fi ;;
      browser)  if staged=$(lane_browser "$url"); then fetched="$staged"; lane="browser"; fi ;;
      deepseek) if staged=$(lane_deepseek "$url"); then fetched="$staged"; lane="deepseek"; fi ;;
      auto)
        if prefer_deepseek "$dom"; then
          if staged=$(lane_deepseek "$url"); then fetched="$staged"; lane="deepseek"
          elif staged=$(lane_browser "$url"); then fetched="$staged"; lane="browser"
          elif staged=$(lane_curl "$url"); then fetched="$staged"; lane="curl"; fi
        else
          if staged=$(lane_curl "$url"); then fetched="$staged"; lane="curl"
          elif staged=$(lane_browser "$url"); then fetched="$staged"; lane="browser"
          elif staged=$(lane_deepseek "$url"); then fetched="$staged"; lane="deepseek"; fi
        fi ;;
      *) die "未知 lane: $MODE" ;;
    esac
  fi
  [ -n "$fetched" ] || return 1

  CUR_TEXT="$fetched"; CUR_LANE="$lane"
  local meta
  meta=$(URL="$orig_url" LANE="$lane" Q="$q" D="$DUMP" python3 -c '
import json, os
print(json.dumps({"type": "url", "url": os.environ["URL"], "lane": os.environ["LANE"],
  "question": os.environ["Q"], "dump": os.environ["D"]}, ensure_ascii=False))')
  CUR_ID=$(printf '%s' "$fetched" | store_write "$key" "$meta")
  return 0
}

# ---------- 搜索 ----------
search_raw() { # $1 query $2 results ; stdout = formatted text; sets SEARCH_ID
  local q="$1" n="${2:-$RESULTS}" key id resp out
  key="search|$q|$n"
  id=$(store_id "$key")
  if [ "$NO_CACHE" != 1 ] && store_fresh "$id"; then
    SEARCH_ID="$id"; cat "$CACHE_DIR/$id"; return 0
  fi
  load_key
  local payload
  payload=$(Q="$q" python3 -c 'import json, os
print(json.dumps({"model": "deepseek-flash", "tools": [{"type": "deepseek_web_search"}],
  "max_tokens": 2000, "messages": [{"role": "user", "content": os.environ["Q"]}]}, ensure_ascii=False))')
  resp=$(ds_post "$payload") || return 1
  out=$(printf '%s' "$resp" | N="$n" python3 -c '
import json, sys
n = int(sys.argv[1]) if len(sys.argv) > 1 else 8
try: d = json.load(sys.stdin)
except Exception: print("搜索响应解析失败", file=sys.stderr); sys.exit(1)
if "error" in d: print("API error:", d["error"], file=sys.stderr); sys.exit(1)
m = d["choices"][0]["message"]
seen = set(); rows = []
for g in (m.get("server_tool_calls") or []):
    for c in g.get("calls", []):
        for s in (c.get("sources") or []):
            u = s.get("url")
            if not u or u in seen: continue
            seen.add(u)
            rows.append((u, s.get("title") or "", (s.get("snippet") or "").replace("\n", " ").strip()))
if rows:
    for u, title, sn in rows[:n]:
        print("### " + title)
        print(u)
        if sn: print(sn[:400])
        print()
    print("--- %d 条结果 ---" % min(len(rows), n), file=sys.stderr)
else:
    ans = (m.get("content") or "").strip()
    if ans: print(ans)
    else: print("没有搜索结果", file=sys.stderr); sys.exit(3)
' "$n") || return 1
  local meta
  meta=$(Q="$q" N="$n" python3 -c 'import json, os
print(json.dumps({"type": "search", "query": os.environ["Q"], "results": int(os.environ["N"])}, ensure_ascii=False))')
  SEARCH_ID=$(printf '%s' "$out" | store_write "$key" "$meta")
  printf '%s\n' "$out"
}

do_search() {
  local q="$1" out sid
  sid=$(store_id "search|$q|$RESULTS")
  out=$(search_raw "$q" "$RESULTS") || return 1
  printf '%s\n' "$out"
  if [ "$WITH_CONTENT" = 1 ]; then
    local u count=0
    while IFS= read -r u; do
      [ -n "$u" ] || continue
      count=$((count + 1)); [ "$count" -gt 3 ] && break
      log "[with-content] $u"
      if fetch_url "$u" ""; then
        printf '\n### 内容: %s (lane=%s id=%s)\n' "$u" "$CUR_LANE" "${CUR_ID:0:12}"
        printf '%s\n' "$CUR_TEXT" | python3 -c '
import sys
t = sys.stdin.read()
lim = 1500
if len(t) > lim:
    print(t[:lim])
    print("\n…（已截取前 %d/%d 字符，完整用 fetch --id %s）" % (lim, len(t), sys.argv[1]))
else:
    print(t)' "${CUR_ID:0:12}"
      else
        printf '\n### 内容: %s\n抓取失败\n' "$u"
      fi
    done < <(printf '%s\n' "$out" | grep -E '^https?://' | head -3)
  fi
  log "搜索缓存 id=${sid:0:12}（fetch --id ${sid:0:12}）"
}

# ---------- source_check ----------
run_check() {
  local claim="$1"; shift
  local urls=("$@")
  if [ ${#urls[@]} -eq 0 ]; then
    log "[check] 未给 URL，先用断言搜索取来源"
    local sout
    sout=$(search_raw "$claim" 5) || die "搜索失败，无法收集证据"
    while IFS= read -r u; do
      [ -n "$u" ] && urls+=("$u")
    done < <(printf '%s\n' "$sout" | grep -E '^https?://' | awk '!seen[$0]++' | head -5)
  fi
  [ ${#urls[@]} -gt 0 ] || die "没有可用的证据来源"
  local tmp
  tmp=$(mktemp -d "$CACHE_DIR/check.XXXXXX") || die "mktemp 失败"
  local i=0 idx="$tmp/index.tsv" fails="$tmp/failed.tsv"
  : > "$idx"; : > "$fails"
  for u in "${urls[@]}"; do
    i=$((i + 1))
    if fetch_url "$u" ""; then
      printf '%s' "$CUR_TEXT" > "$tmp/$i.txt"
      printf '%s\t%s\t%s\t%s\t%s\n' "$i" "$u" "$CUR_LANE" "${CUR_ID:0:12}" "${#CUR_TEXT}" >> "$idx"
    else
      printf '%s\n' "$u" >> "$fails"
    fi
  done
  local out
  out=$(CLAIM="$claim" TMPD="$tmp" python3 -c '
import os, re, sys
claim = os.environ["CLAIM"]; tmp = os.environ["TMPD"]
idx, fails = [], []
try:
    for line in open(os.path.join(tmp, "index.tsv"), encoding="utf-8"):
        p = line.rstrip("\n").split("\t")
        if len(p) >= 5: idx.append(p)
except OSError: pass
try:
    fails = [x.strip() for x in open(os.path.join(tmp, "failed.tsv"), encoding="utf-8") if x.strip()]
except OSError: pass
# 关键词：ASCII 词（>=2）+ CJK bigram
toks = set(w.lower() for w in re.findall(r"[A-Za-z0-9][A-Za-z0-9_.-]{1,}", claim))
cjk = "".join(re.findall(r"[\u4e00-\u9fff]+", claim))
for run in re.findall(r"[\u4e00-\u9fff]+", claim):
    for i in range(len(run) - 1): toks.add(run[i:i+2])
if not toks:
    toks = set(claim.lower().split())
out = ["## source_check: " + claim, "（按词面匹配抽取的引文，供人工判断，不构成语义结论）", ""]
budget = 4000
def add(s):
    global budget
    if budget <= 0: return False
    if len(s) + 1 > budget:
        s = s[:budget-1] + "…"
    out.append(s); budget -= len(s) + 1
    return True
for p in idx:
    num, url, lane, cid, nchar = p[0], p[1], p[2], p[3], p[4]
    try:
        text = open(os.path.join(tmp, num + ".txt"), encoding="utf-8", errors="replace").read()
    except OSError:
        text = ""
    lines = text.splitlines()
    units = []
    for ln, line in enumerate(lines, 1):
        line = line.strip()
        if not line: continue
        parts = re.split(r"(?<=[。！？!?;；])\s*", line)
        for part in parts:
            part = part.strip()
            if 12 <= len(part) <= 500:
                low = part.lower()
                score = sum(1 for t in toks if t in low)
                if score > 0:
                    units.append((score, ln, part))
    units.sort(key=lambda x: (-x[0], x[1]))
    picked, seen = [], set()
    for sc, ln, part in units:
        if part in seen: continue
        seen.add(part); picked.append((sc, ln, part))
        if len(picked) >= 2: break
    if not add(f"### {len(picked)} 处引文 · {url} (lane={lane}, id={cid}, {nchar} chars)" if picked else f"### {url} (lane={lane}, id={cid}, {nchar} chars) — 无词面匹配"):
        break
    for sc, ln, part in picked:
        if len(part) > 400: part = part[:399] + "…"
        if not add(f"- [L{ln} score={sc}] {part}"):
            break
    add("")
for u in fails:
    add("- 抓取失败: " + u)
if budget <= 0:
    out.append("…（已到 4000 字符证据上限）")
print("\n".join(out).rstrip())
')
  rm -rf "$tmp"
  [ -n "$out" ] || die "证据生成失败"
  printf '%s\n' "$out" | emit_text
}

# ---------- 输出（截断 / find / offset / limit / -o） ----------
# stdin = 内容；使用全局 OUT_ID / FIND / OFFSET / LIMIT / MAX_OUT / OUTFILE
emit_text() {
  if [ -n "$OUTFILE" ]; then
    cat > "$OUTFILE"
    log "→ $OUTFILE"
    return 0
  fi
  local tmpf
  tmpf=$(mktemp "$CACHE_DIR/.emit.XXXXXX") || die "mktemp 失败"
  cat > "$tmpf"
  python3 - "$tmpf" "$MAX_OUT" "${OUT_ID:-}" "$FIND" "$OFFSET" "$LIMIT" <<'PY'
import sys
t = open(sys.argv[1], encoding="utf-8", errors="replace").read()
maxout = int(sys.argv[2]); out_id = sys.argv[3]
find = sys.argv[4]; offset = int(sys.argv[5]); limit = int(sys.argv[6])
if find:
    lines = t.splitlines()
    needle = find.lower()
    out = []
    last = -10
    for i, line in enumerate(lines):
        if needle in line.lower():
            lo, hi = max(0, i - 1), min(len(lines) - 1, i + 1)
            if lo <= last + 1:
                lo = last + 1
            for j in range(lo, hi + 1):
                out.append("L%d: %s" % (j + 1, lines[j]))
            last = hi
    if not out:
        sys.stderr.write("未找到 %r（共 %d 行）\n" % (find, len(lines)))
        sys.exit(0)
    t = "\n".join(out)
if offset > 0 or limit > 0:
    t = t[offset:offset + limit] if limit > 0 else t[offset:]
if maxout > 0 and len(t) > maxout:
    sys.stdout.write(t[:maxout])
    if not t[:maxout].endswith("\n"):
        sys.stdout.write("\n")
    sys.stdout.write("\n[fetch] 已截断：显示 %d/%d 字符。完整内容 id=%s；续读：fetch --id %s --offset %d（或 --full）\n"
                     % (maxout, len(t), out_id[:12], out_id[:12], offset + maxout))
else:
    sys.stdout.write(t)
    if t and not t.endswith("\n"):
        sys.stdout.write("\n")
PY
  rm -f "$tmpf"
}

# ---------- 参数解析 ----------
URLS=()
while [ $# -gt 0 ]; do
  case "$1" in
    --search)       SEARCH_Q="${2:-}"; shift 2 ;;
    --ask)          QUESTION="${2:-}"; shift 2 ;;
    --lane)         MODE="${2:-auto}"; shift 2 ;;
    --dump)         DUMP="${2:-markdown}"; shift 2 ;;
    --timeout)      TO="${2:-60}"; shift 2 ;;
    --results)      RESULTS="${2:-8}"; shift 2 ;;
    --max-chars)    MAX_OUT="${2:-16000}"; shift 2 ;;
    --full)         MAX_OUT=0; shift ;;
    --no-cache)     NO_CACHE=1; shift ;;
    --with-content) WITH_CONTENT=1; shift ;;
    --id)           ID="${2:-}"; shift 2 ;;
    --offset)       OFFSET="${2:-0}"; shift 2 ;;
    --limit)        LIMIT="${2:-0}"; shift 2 ;;
    --find)         FIND="${2:-}"; shift 2 ;;
    --check)        CHECK="${2:-}"; shift 2 ;;
    -o)             OUTFILE="${2:-}"; shift 2 ;;
    -h|--help)      usage; exit 0 ;;
    -*)             die "未知选项 $1（fetch -h 看用法）" ;;
    *)              URLS+=("$1"); shift ;;
  esac
done

# ---------- 模式分发 ----------
if [ -n "$ID" ]; then
  full=$(resolve_id "$ID")
  OUT_ID="$full"
  if [ -f "$CACHE_DIR/$full.json" ]; then
    log "meta: $(cat "$CACHE_DIR/$full.json")"
  fi
  cat "$CACHE_DIR/$full" | emit_text
  exit 0
fi

if [ -n "$CHECK" ]; then
  OUT_ID=""
  run_check "$CHECK" "${URLS[@]}"
  exit $?
fi

if [ -n "$SEARCH_Q" ]; then
  OUT_ID=$(store_id "search|$SEARCH_Q|$RESULTS")
  out=$(do_search "$SEARCH_Q") || die "搜索失败"
  if [ -n "$OUTFILE" ]; then
    printf '%s\n' "$out" > "$OUTFILE"; log "→ $OUTFILE"
  else
    printf '%s\n' "$out" | emit_text
  fi
  exit 0
fi

[ ${#URLS[@]} -gt 0 ] || { usage; exit 1; }

rc_all=0
for url in "${URLS[@]}"; do
  [ ${#URLS[@]} -gt 1 ] && log "── $url"
  if fetch_url "$url" "$QUESTION"; then
    [ "$CUR_LANE" = cache ] || log "[lane] $CUR_LANE"
    OUT_ID="$CUR_ID"
    printf '%s\n' "$CUR_TEXT" | emit_text
    log "id=${CUR_ID:0:12}（完整/分页：fetch --id ${CUR_ID:0:12} [--offset N] [--find 词]）"
  else
    status=$?
    log "抓取失败：$url"
    rc_all=2
  fi
done
exit $rc_all
