-- gradle plugin for keep-mirrors.
--
-- Contract v1.0. See docs/plugin-contract.md for the full reference.
--
-- Gradle has no global repository setting in a config file: repositories are
-- declared per build. The one user-level hook that applies to every build is an
-- init script, so this plugin writes ~/.gradle/init.d/keep-mirrors.gradle and
-- lets Gradle load it automatically.
--
-- Two placement rules make the mirror actually win:
--
--   * repositories are registered before the project declares its own, so the
--     mirror is queried first. Project-specific repositories (company Nexus,
--     jitpack) are appended afterwards by the build script and keep working.
--   * pluginManagement is configured in beforeSettings, which runs before
--     settings.gradle is evaluated. Configuring it later would leave the
--     default plugin portal already in use.
--
-- Modern builds centralise repositories in settings.gradle's
-- dependencyResolutionManagement. With RepositoriesMode.FAIL_ON_PROJECT_REPOS
-- the build *fails* if anything adds project repositories - including an init
-- script - so those builds get the settings-level list and no project-level
-- one. That mode check is why the script reads repositoriesMode instead of
-- blindly calling allprojects.

local M = {}

M.api       = { major = 1, minor = 0 }
M.id        = "gradle"
M.version   = "1.0.0"
M.title     = "Java / Gradle"
M.category  = "language"
M.author    = "keep-mirrors"
M.license   = "MIT"
M.homepage  = "https://github.com/morning-start/keep-mirrors/blob/master/internal/plugins/gradle.lua"
M.description = "~/.gradle/init.d 的初始化脚本：项目仓库之前插入镜像，pluginManagement 与 dependencyResolutionManagement 一并覆盖"
M.platforms = { "windows", "linux", "darwin" }
M.detects   = { "gradle" }
M.envs      = {}

local BLOCK = "gradle"

M.presets = {
  { id = "aliyun", label = "阿里云",
    opts = {
      central = "https://maven.aliyun.com/repository/public",
      google  = "https://maven.aliyun.com/repository/google",
      plugins = "https://maven.aliyun.com/repository/gradle-plugin",
    } },
  -- Huawei's maven repository proxies Google as well as Central, so one
  -- endpoint covers both; it has no Gradle plugin portal mirror, and the
  -- generated script keeps gradlePluginPortal() as the fallback.
  { id = "huawei", label = "华为云",
    opts = { central = "https://repo.huaweicloud.com/repository/maven/" } },
  { id = "tencent", label = "腾讯云",
    opts = {
      central = "https://mirrors.cloud.tencent.com/nexus/repository/maven-public/",
      plugins = "https://mirrors.cloud.tencent.com/nexus/repository/gradle-plugins/",
    } },
  { id = "official", label = "官方源",
    note = "repo.maven.apache.org / dl.google.com / plugins.gradle.org",
    opts = {} },
}

M.settings = {
  { key = "central", type = "string", label = "Maven Central 镜像",
    default = "", validate = "url",
    help = "项目依赖的主仓库；留空则不加这一条" },
  { key = "google",  type = "string", label = "Google Maven 镜像",
    default = "", validate = "url",
    help = "Android / androidx 依赖；镜像本身代理了 Google 时可以留空" },
  { key = "plugins", type = "string", label = "Gradle 插件门户镜像",
    default = "", validate = "url",
    help = "插件解析；留空则回落到官方 gradlePluginPortal()" },
}

-- helpers

local HEAD = ">>> keep-mirrors:" .. BLOCK .. " >>>"
local TAIL = "<<< keep-mirrors:" .. BLOCK .. " <<<"

-- GRADLE_USER_HOME is honoured only when it points at an existing directory;
-- an inherited value for a machine-specific location would otherwise send our
-- writes where the user did not choose (same rule as cargo's CARGO_HOME).
local function gradle_home()
  local h = km.env.get("GRADLE_USER_HOME")
  if h and h ~= "" and km.fs.exists(h) then return h end
  return km.home() .. "/.gradle"
end

local function init_path()
  return gradle_home() .. "/init.d/keep-mirrors.gradle"
end

local function trim(s)
  return (s:gsub("^%s*(.-)%s*$", "%1"))
end

local function trim_slash(s)
  return (s:gsub("/+$", ""))
end

local function current_block(body)
  if not body then return nil end
  local s = body:find(HEAD, 1, true)
  if not s then return nil end
  local e = body:find(TAIL, s, true)
  if not e then return nil end
  return body:sub(s, e)
end

-- repo_list returns the mirror endpoints in a fixed order. The order is what
-- keeps the generated script byte-identical between applies: an unordered
-- traversal would rewrite the block on every run.
local function repo_list(opts)
  local out = {}
  for _, key in ipairs({ "central", "google", "plugins" }) do
    local u = trim_slash(trim(opts[key] or ""))
    if u ~= "" then table.insert(out, u) end
  end
  return out
end

-- The generated init script. Everything in it is ASCII on purpose: Gradle
-- compiles build scripts with the platform default encoding on some JDKs, and
-- a UTF-8 comment read as GBK is at best unreadable.
local function script_body(repos)
  local b = {
    "// Managed by keep-mirrors: the block between the sentinels is",
    "// rewritten on every apply. Restore the official sources with",
    "//   km apply gradle --preset=official",
    "//",
    "// The mirror repositories are registered before the ones the build",
    "// declares, so they are queried first. Build-specific repositories",
    "// (company Nexus, jitpack) are appended afterwards and still work.",
    "",
    "def kmRepos = [",
  }
  for _, u in ipairs(repos) do
    table.insert(b, "  '" .. u .. "',")
  end
  table.insert(b, "]")
  table.insert(b, "")
  table.insert(b, "def kmAdd = { handler ->")
  table.insert(b, "  kmRepos.each { u -> handler.maven { url u } }")
  table.insert(b, "}")
  table.insert(b, "")
  table.insert(b, "// pluginManagement must be configured before settings.gradle is")
  table.insert(b, "// evaluated; afterwards the default plugin portal is already in use.")
  table.insert(b, "try {")
  table.insert(b, "  beforeSettings { settings ->")
  table.insert(b, "    settings.pluginManagement {")
  table.insert(b, "      repositories {")
  table.insert(b, "        kmAdd(delegate)")
  table.insert(b, "        gradlePluginPortal()")
  table.insert(b, "      }")
  table.insert(b, "    }")
  table.insert(b, "    // Gradle 6.8+ lets a build centralise dependency repositories in")
  table.insert(b, "    // settings.gradle; add the mirrors there as well so they come first.")
  table.insert(b, "    try {")
  table.insert(b, "      settings.dependencyResolutionManagement {")
  table.insert(b, "        repositories { kmAdd(delegate) }")
  table.insert(b, "      }")
  table.insert(b, "    } catch (MissingMethodException ignored) {")
  table.insert(b, "      // Gradle < 6.8 has no dependencyResolutionManagement.")
  table.insert(b, "    }")
  table.insert(b, "  }")
  table.insert(b, "} catch (MissingMethodException ignored) {")
  table.insert(b, "  // Gradle < 6.0 has no beforeSettings and no pluginManagement.")
  table.insert(b, "}")
  table.insert(b, "")
  table.insert(b, "// Project repositories, unless the build forbids them. With")
  table.insert(b, "// RepositoriesMode.FAIL_ON_PROJECT_REPOS any project-level repository")
  table.insert(b, "// (even one from an init script) fails the build, so the settings-level")
  table.insert(b, "// list above is the only place to put the mirrors there.")
  table.insert(b, "settingsEvaluated { settings ->")
  table.insert(b, "  def projectRepos = true")
  table.insert(b, "  try {")
  table.insert(b, "    projectRepos = settings.dependencyResolutionManagement.repositoriesMode")
  table.insert(b, "      .get().name() != 'FAIL_ON_PROJECT_REPOS'")
  table.insert(b, "  } catch (Throwable ignored) {")
  table.insert(b, "    // Older Gradle: project repositories are always allowed.")
  table.insert(b, "  }")
  table.insert(b, "")
  table.insert(b, "  gradle.allprojects { project ->")
  table.insert(b, "    // buildscript repositories are a separate handler and are never")
  table.insert(b, "    // covered by RepositoriesMode.")
  table.insert(b, "    project.buildscript {")
  table.insert(b, "      repositories { kmAdd(delegate) }")
  table.insert(b, "    }")
  table.insert(b, "    if (projectRepos) {")
  table.insert(b, "      try {")
  table.insert(b, "        project.repositories { kmAdd(delegate) }")
  table.insert(b, "      } catch (Exception ignored) {")
  table.insert(b, "        // A settings plugin switched the mode after evaluation.")
  table.insert(b, "      }")
  table.insert(b, "    }")
  table.insert(b, "  }")
  table.insert(b, "}")
  return table.concat(b, "\n")
end

local function current_primary()
  local blk = current_block(km.fs.read(init_path()))
  if not blk then return nil end
  -- The list is rendered as single-quoted strings; the first one is the
  -- central mirror (repo_list order).
  local u = blk:match("'([^']+)'")
  if u then return trim(u) end
  return nil
end

local function gradle_present()
  for _, c in ipairs(M.detects) do
    if km.fs.which(c) then return true end
  end
  return false
end

-- contract functions

function M.status(ctx)
  local body = km.fs.read(init_path())
  local cur = current_primary() or ""
  local note = ""
  -- An empty file is the leftover of a restore; only non-empty content
  -- without our sentinels is somebody else's script.
  if cur == "" and body and trim(body) ~= "" and body:find("keep-mirrors", 1, true) == nil then
    note = "init.d/keep-mirrors.gradle 已存在，但不是 keep-mirrors 写入的内容"
  end
  return {
    installed = gradle_present(),
    current   = cur,
    healthy   = true,
    note      = note,
  }
end

function M.plan(ctx, opts)
  local repos = repo_list(opts)
  local path  = init_path()

  local changes = {}
  local warnings = {}

  if #repos == 0 then
    -- Restore the official sources: strip the block. Leaving an empty list in
    -- the script would keep an init script alive that adds nothing, and the
    -- user would have to know it is inert.
    table.insert(changes, {
      kind   = "config-remove",
      file   = path,
      format = "slash",
      block  = BLOCK,
    })
    return { changes = changes, warnings = warnings }
  end

  table.insert(changes, {
    kind   = "config",
    file   = path,
    format = "slash",
    syntax = "raw",
    block  = BLOCK,
    body   = script_body(repos),
  })
  return { changes = changes, warnings = warnings }
end

function M.benchmark(ctx, urls)
  local out = {}
  for _, u in ipairs(urls) do
    local base = trim_slash(u)
    local ms, ok, err
    -- maven-metadata.xml is the cheapest response any of these repositories
    -- serves, whether it is a Central proxy, a Google proxy or a plugin portal.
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
