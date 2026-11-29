-- maven plugin for keep-mirrors.
--
-- Contract v1.0. See docs/plugin-contract.md for the full reference.
--
-- Maven has no mirror environment variable: ~/.m2/settings.xml is the only
-- user-level place a mirror can live. Two shapes therefore have to work:
--
--   * settings.xml does not exist yet: the managed block carries a complete
--     document, so the file Maven reads is valid on its own, and restoring the
--     official source leaves an empty (harmless) file;
--   * settings.xml already exists: the block is inserted into it - as the
--     first <mirror> inside an existing <mirrors> list, or as a whole <mirrors>
--     element before </settings> when the file has none.
--
-- "First" is not cosmetic: Maven picks the first mirror whose mirrorOf matches
-- and never merges them, so a mirror appended after the user's own <mirror>
-- would simply never be consulted for central.
--
-- Which shape applies has to be decided from the text *outside* the managed
-- block. Reading the raw file would see the <mirrors> inside our own document
-- block and nest a second block inside it.

local M = {}

M.api       = { major = 1, minor = 0 }
M.id        = "maven"
M.version   = "1.0.0"
M.title     = "Java / Maven"
M.category  = "language"
M.author    = "keep-mirrors"
M.license   = "MIT"
M.homepage  = "https://github.com/morning-start/keep-mirrors/blob/master/internal/plugins/maven.lua"
M.description = "~/.m2/settings.xml 的 <mirrors> 托管块：central 走镜像，已有的 settings.xml 原样保留"
M.platforms = { "windows", "linux", "darwin" }
M.detects   = { "mvn" }
M.envs      = {}

-- The mirror id inside settings.xml, and the managed-block name in the file.
local MIRROR_ID = "keep-mirrors"
local BLOCK     = "maven"

M.presets = {
  { id = "aliyun", label = "阿里云",
    opts = { url = "https://maven.aliyun.com/repository/public" } },
  { id = "huawei", label = "华为云",
    opts = { url = "https://repo.huaweicloud.com/repository/maven/" } },
  { id = "tencent", label = "腾讯云",
    opts = { url = "https://mirrors.cloud.tencent.com/nexus/repository/maven-public/" } },
  { id = "official", label = "官方源",
    note = "repo.maven.apache.org/maven2",
    opts = { url = "" } },
}

M.settings = {
  { key = "url", type = "string", label = "镜像地址",
    default = "", validate = "url",
    help = "留空则恢复官方源（摘除托管块）" },
  { key = "mirror_of", type = "choice", label = "mirrorOf",
    default = "central",
    choices = { "central", "external:*", "*" },
    help = "central 只替换 Maven Central；* 会把公司私服等所有仓库也指向镜像" },
}

-- helpers

local HEAD = ">>> keep-mirrors:" .. BLOCK .. " >>>"
local TAIL = "<<< keep-mirrors:" .. BLOCK .. " <<<"

local function settings_path()
  return km.home() .. "/.m2/settings.xml"
end

local function trim(s)
  return (s:gsub("^%s*(.-)%s*$", "%1"))
end

local function trim_slash(s)
  return (s:gsub("/+$", ""))
end

local function xml_escape(s)
  s = s:gsub("&", "&amp;")
  s = s:gsub("<", "&lt;")
  s = s:gsub(">", "&gt;")
  return s
end

-- One <mirror> element at the given indentation.
local function mirror_xml(pad, url, mirror_of)
  return table.concat({
    pad .. "<mirror>",
    pad .. "  <id>" .. MIRROR_ID .. "</id>",
    pad .. "  <name>keep-mirrors</name>",
    pad .. "  <url>" .. xml_escape(url) .. "</url>",
    pad .. "  <mirrorOf>" .. xml_escape(mirror_of) .. "</mirrorOf>",
    pad .. "</mirror>",
  }, "\n")
end

-- A complete settings.xml, used only when there is no file to preserve.
local function document(url, mirror_of)
  return table.concat({
    '<settings xmlns="http://maven.apache.org/SETTINGS/1.2.0"',
    '          xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"',
    '          xsi:schemaLocation="http://maven.apache.org/SETTINGS/1.2.0 https://maven.apache.org/xsd/settings-1.2.0.xsd">',
    "  <mirrors>",
    mirror_xml("    ", url, mirror_of),
    "  </mirrors>",
    "</settings>",
  }, "\n")
end

-- The managed block, or nil. The sentinels are located with plain finds:
-- '-' is not a pattern metacharacter outside a character class, and writing
-- '%-' would make the search lazy and silently never match.
local function current_block(body)
  if not body then return nil end
  local s = body:find(HEAD, 1, true)
  if not s then return nil end
  local e = body:find(TAIL, s, true)
  if not e then return nil end
  return body:sub(s, e)
end

-- Everything the file says outside our block. Shape detection needs this:
-- within the block there is always a settings document once one has been
-- written, which would otherwise be mistaken for a user-owned file.
local function outside_block(body)
  if not body then return "" end
  local s = body:find(HEAD, 1, true)
  if not s then return body end
  local e = body:find(TAIL, s, true)
  if not e then return body end

  local line_start = 1
  local nl = body:sub(1, s - 1):match(".*()\n")
  if nl then line_start = nl + 1 end
  local line_end = body:find("\n", e, true) or (#body + 1)
  return body:sub(1, line_start - 1) .. body:sub(line_end)
end

-- shape reports how the block must be placed for this file, or nil plus the
-- reason the file cannot be managed safely.
local function shape(body)
  if not body or trim(body) == "" then
    return "document"
  end
  local rest = outside_block(body)
  if trim(rest) == "" then
    return "document"
  end

  -- A line holding both tags cannot take a multi-line insertion: the block
  -- would land outside the list it is supposed to join.
  local mirrors_line = rest:match("<mirrors[^\n]*")
  if mirrors_line and mirrors_line:find("</mirrors>", 1, true) then
    return nil, "<mirrors> 与 </mirrors> 写在同一行，无法安全插入托管块"
  end
  if rest:find("<mirrors[ \t]*/>") then
    return nil, "settings.xml 里的 <mirrors/> 是自闭合空元素，请先展开成 <mirrors></mirrors>"
  end

  if rest:find("<mirrors", 1, true) and rest:find("</mirrors>", 1, true) then
    return "mirror", nil, rest
  end
  if rest:find("</settings>", 1, true) then
    return "mirrors", nil, rest
  end
  return nil, "无法识别的 settings.xml：找不到 </settings> 或 <mirrors> 可插入"
end

local function current_url()
  local blk = current_block(km.fs.read(settings_path()))
  if not blk then return nil end
  -- One line, empty-tolerant: %s would cross the newline and a + would skip
  -- an empty value, both of which have bitten the other plugins.
  local u = blk:match("<url>[ \t]*([^<\n]*)[ \t]*</url>")
  if u then return trim(u) end
  return nil
end

local function maven_present()
  for _, c in ipairs(M.detects) do
    if km.fs.which(c) then return true end
  end
  return false
end

-- contract functions

function M.status(ctx)
  local body = km.fs.read(settings_path())
  local cur = current_url() or ""
  local note = ""
  -- Match "<mirror" followed by whitespace, slash or ">": a plain "<mirror"
  -- also matches <mirrors>, so an empty list would look like someone else's
  -- configuration.
  if cur == "" and body and not current_block(body) and body:match("<mirror[%s/>]") then
    -- Someone else configured a mirror. We are not managing it, and saying so
    -- is better than letting the empty badge imply "nothing is configured".
    note = "settings.xml 已有自己的 mirror 配置，未由 keep-mirrors 管理"
  end
  return {
    installed = maven_present(),
    current   = cur,
    healthy   = true,
    note      = note,
  }
end

function M.plan(ctx, opts)
  local url       = trim(opts.url or "")
  local mirror_of = trim(opts.mirror_of or "")
  if mirror_of == "" then mirror_of = "central" end
  local path = settings_path()

  local changes = {}
  local warnings = {}

  if url == "" then
    -- Restore the official source: strip the block. Writing an empty <url>
    -- would leave a mirror pointing at nothing, and Maven would fail every
    -- artifact it tries to resolve through it.
    table.insert(changes, {
      kind   = "config-remove",
      file   = path,
      format = "xml",
      block  = BLOCK,
    })
    return { changes = changes, warnings = warnings }
  end

  url = trim_slash(url)
  local s, why, rest = shape(km.fs.read(path))
  if not s then
    -- Refusing beats writing a block into a place Maven would not read: the
    -- user would see "applied" while nothing changed.
    table.insert(warnings, why .. "；settings.xml 未改动")
    return { changes = changes, warnings = warnings }
  end

  local body, before, after = "", "", ""
  if s == "document" then
    body = document(url, mirror_of)
  elseif s == "mirror" then
    body = mirror_xml("    ", url, mirror_of)
    -- Inserted on the line after <mirrors>, so ours is the first match.
    after = "<mirrors"
    if rest and rest:match("<mirror[%s/>]") then
      -- Maven picks the first matching mirror and never merges, so a user
      -- mirror ahead of ours would win. Ours goes first on purpose, but the
      -- user should know their own entry just lost precedence for central.
      table.insert(warnings,
        "settings.xml 已有 mirror 条目；keep-mirrors 的镜像排在它们之前（Maven 只取第一个匹配项）")
    end
  else
    body = table.concat({
      "  <mirrors>",
      mirror_xml("    ", url, mirror_of),
      "  </mirrors>",
    }, "\n")
    before = "</settings>"
  end

  table.insert(changes, {
    kind   = "config",
    file   = path,
    format = "xml",
    syntax = "raw",
    block  = BLOCK,
    body   = body,
    before = before,
    after  = after,
  })
  return { changes = changes, warnings = warnings }
end

function M.benchmark(ctx, urls)
  local out = {}
  for _, u in ipairs(urls) do
    local base = trim_slash(u)
    local ms, ok, err
    -- maven-metadata.xml is the smallest useful response a repository serves;
    -- asking for maven-core keeps the payload tiny.
    local t0 = os.clock()
    local r, e = km.http.get(base .. "/org/apache/maven/maven-core/maven-metadata.xml", { timeout = 8 })
    ms = math.floor((os.clock() - t0) * 1000)
    if r then
      ok = r.status < 500
    else
      err = tostring(e)
    end
    table.insert(out, { name = base:gsub("^https?://", ""):gsub("/.*$", ""), url = u, ms = ms, ok = ok == true, err = err })
  end
  return out
end

return M
