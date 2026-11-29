package main

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keep-mirrors/internal/app"
	"keep-mirrors/internal/core"
	"keep-mirrors/internal/paths"
	"keep-mirrors/internal/provider"
)

// java_test.go covers the two JVM plugins end to end: the file each one owns,
// the read-back status, and the restore-official path. Both write a file whose
// grammar is not key = value (settings.xml, a Groovy init script), which is why
// they exercise the raw-body / anchored-block change shape.

// planPreset resolves and describes one preset without applying it.
func planPreset(t *testing.T, p provider.Provider, m *app.Model, id string) *core.Plan {
	t.Helper()
	opts, pid, err := resolvePreset(p, id)
	if err != nil {
		t.Fatalf("%s: resolvePreset(%s): %v", p.ID(), id, err)
	}
	plan, err := p.Plan(m.Ctx(), withPreset(opts, pid))
	if err != nil {
		t.Fatalf("%s: Plan(%s): %v", p.ID(), id, err)
	}
	plan.PresetID = pid
	if err := plan.Describe(); err != nil {
		t.Fatalf("%s: Describe(%s): %v", p.ID(), id, err)
	}
	return plan
}

func applyPlan(t *testing.T, plan *core.Plan) {
	t.Helper()
	if _, err := core.Apply(plan); err != nil {
		t.Fatalf("%s: Apply: %v", plan.Provider, err)
	}
}

func assertWellFormedXML(t *testing.T, data []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("settings.xml is not well-formed XML: %v\n%s", err, data)
		}
	}
}

// mavenSettingsFixture is a settings.xml with no <mirrors> list and a proxy
// section: the plugin has to add a <mirrors> element without touching either.
func mavenSettingsFixture() string {
	lines := []string{
		"<settings xmlns=\"http://maven.apache.org/SETTINGS/1.2.0\">",
		"  <proxies>",
		"    <proxy><id>corp</id><active>true</active></proxy>",
		"  </proxies>",
		"  <mirrors>",
		"    <mirror>",
		"      <id>corp</id>",
		"      <url>https://nexus.corp.invalid/repository/maven-public/</url>",
		"      <mirrorOf>central</mirrorOf>",
		"    </mirror>",
		"  </mirrors>",
		"</settings>",
		"",
	}
	return strings.Join(lines, "\n")
}

// TestMavenKeepsExistingSettings is the core promise of the Maven plugin: an
// existing settings.xml is edited, never replaced. The user's proxies and
// corporate mirror must survive, and restoring the official source must put
// the file back byte for byte.
func TestMavenKeepsExistingSettings(t *testing.T) {
	sandbox(t)

	reg, diag, err := loadRegistry()
	if err != nil {
		t.Fatalf("loadRegistry: %v", err)
	}
	reportBroken(diag)

	p, ok := reg.Get("maven")
	if !ok {
		t.Fatal("maven provider missing")
	}
	m := app.New(reg)
	m.Cursor = indexOf(reg, "maven")

	settings := filepath.Join(paths.Home(), ".m2", "settings.xml")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	original := mavenSettingsFixture()
	if err := os.WriteFile(settings, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	applyPlan(t, planPreset(t, p, m, "aliyun"))
	got, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	body := string(got)
	assertWellFormedXML(t, got)

	if !strings.Contains(body, "<proxies>") {
		t.Errorf("the user's <proxies> section was lost:\n%s", body)
	}
	if !strings.Contains(body, "<id>corp</id>") {
		t.Errorf("the user's corporate mirror was lost:\n%s", body)
	}
	if !strings.Contains(body, "https://maven.aliyun.com/repository/public") {
		t.Errorf("the mirror URL is missing:\n%s", body)
	}
	// Maven picks the first matching mirror and never merges, so ours has to
	// come before the corporate one for central. Compare against the corporate
	// repo URL: "<id>corp</id>" also appears in <proxies> above <mirrors>.
	if strings.Index(body, "<id>keep-mirrors</id>") > strings.Index(body, "nexus.corp.invalid") {
		t.Errorf("keep-mirrors is listed after the corporate mirror, so it would never be used:\n%s", body)
	}

	if st := p.Status(m.Ctx()); st.Current != "https://maven.aliyun.com/repository/public" {
		t.Errorf("status current = %q after apply", st.Current)
	}

	// Restore: byte-for-byte the file the user had.
	applyPlan(t, planPreset(t, p, m, "official"))
	back, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != original {
		t.Errorf("the official preset did not restore the file:\n got %q\nwant %q", back, original)
	}
	if st := p.Status(m.Ctx()); st.Current != "" {
		t.Errorf("status current = %q after restore, want empty", st.Current)
	}
	if plan := planPreset(t, p, m, "official"); !plan.Empty() {
		t.Errorf("restoring an already-restored settings.xml produced %d change(s)", plan.ChangeCount())
	}
}

// TestMavenCreatesSettingsWhenAbsent: with no settings.xml there is nothing to
// preserve, so the block carries a whole document. It has to be valid XML and
// removable back to an empty file.
func TestMavenCreatesSettingsWhenAbsent(t *testing.T) {
	sandbox(t)

	reg, diag, err := loadRegistry()
	if err != nil {
		t.Fatalf("loadRegistry: %v", err)
	}
	reportBroken(diag)
	p, ok := reg.Get("maven")
	if !ok {
		t.Fatal("maven provider missing")
	}
	m := app.New(reg)
	m.Cursor = indexOf(reg, "maven")
	settings := filepath.Join(paths.Home(), ".m2", "settings.xml")

	applyPlan(t, planPreset(t, p, m, "aliyun"))
	got, err := os.ReadFile(settings)
	if err != nil {
		t.Fatalf("settings.xml was not created: %v", err)
	}
	assertWellFormedXML(t, got)
	if !strings.Contains(string(got), "<settings xmlns=") {
		t.Errorf("the created file has no <settings> root:\n%s", got)
	}
	if st := p.Status(m.Ctx()); st.Current != "https://maven.aliyun.com/repository/public" {
		t.Errorf("status current = %q after apply", st.Current)
	}

	applyPlan(t, planPreset(t, p, m, "official"))
	back, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(back), "keep-mirrors") {
		t.Errorf("the managed block survived the official preset:\n%s", back)
	}
	if st := p.Status(m.Ctx()); st.Current != "" {
		t.Errorf("status current = %q after restore", st.Current)
	}
}

// TestMavenAddsMirrorsToSettingsWithoutThem covers the third shape: a
// settings.xml that exists (so it must be preserved) but has no <mirrors>
// list, so the block carries the whole element and goes before </settings>.
func TestMavenAddsMirrorsToSettingsWithoutThem(t *testing.T) {
	sandbox(t)

	reg, diag, err := loadRegistry()
	if err != nil {
		t.Fatalf("loadRegistry: %v", err)
	}
	reportBroken(diag)
	p, ok := reg.Get("maven")
	if !ok {
		t.Fatal("maven provider missing")
	}
	m := app.New(reg)
	m.Cursor = indexOf(reg, "maven")

	settings := filepath.Join(paths.Home(), ".m2", "settings.xml")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"<settings xmlns=\"http://maven.apache.org/SETTINGS/1.2.0\">",
		"  <profiles>",
		"    <profile><id>corp</id></profile>",
		"  </profiles>",
		"</settings>",
		"",
	}
	original := strings.Join(lines, "\n")
	if err := os.WriteFile(settings, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	applyPlan(t, planPreset(t, p, m, "tencent"))
	got, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	assertWellFormedXML(t, got)
	body := string(got)
	if !strings.Contains(body, "<profile><id>corp</id></profile>") {
		t.Errorf("the user's profile was lost:\n%s", body)
	}
	if !strings.Contains(body, "<mirrors>") || !strings.Contains(body, "<id>keep-mirrors</id>") {
		t.Errorf("no <mirrors> block was added:\n%s", body)
	}

	applyPlan(t, planPreset(t, p, m, "official"))
	back, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != original {
		t.Errorf("the official preset did not restore the file:\n got %q\nwant %q", back, original)
	}
}

// TestMavenRefusesSelfClosingMirrors: <mirrors/> has no closing tag to anchor
// to, and inserting a second <mirrors> would make the document invalid. The
// plan must warn instead of writing.
func TestMavenRefusesSelfClosingMirrors(t *testing.T) {
	sandbox(t)

	reg, diag, err := loadRegistry()
	if err != nil {
		t.Fatalf("loadRegistry: %v", err)
	}
	reportBroken(diag)
	p, ok := reg.Get("maven")
	if !ok {
		t.Fatal("maven provider missing")
	}
	m := app.New(reg)
	m.Cursor = indexOf(reg, "maven")

	settings := filepath.Join(paths.Home(), ".m2", "settings.xml")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "<settings><mirrors/></settings>\n"
	if err := os.WriteFile(settings, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	plan := planPreset(t, p, m, "aliyun")
	if !plan.Empty() {
		t.Errorf("an unmanageable settings.xml still produced %d change(s)", plan.ChangeCount())
	}
	if len(plan.Warnings) == 0 {
		t.Error("no warning was reported for the self-closing <mirrors/>")
	}
	back, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != original {
		t.Errorf("settings.xml was modified despite the warning:\n%s", back)
	}
}

// TestGradleInitScriptRoundTrip covers the file the Gradle plugin owns. The
// generated script has to keep the lifecycle hooks that make the mirror apply
// to plugin resolution, settings-level repositories and project repositories.
func TestGradleInitScriptRoundTrip(t *testing.T) {
	sandbox(t)

	reg, diag, err := loadRegistry()
	if err != nil {
		t.Fatalf("loadRegistry: %v", err)
	}
	reportBroken(diag)
	p, ok := reg.Get("gradle")
	if !ok {
		t.Fatal("gradle provider missing")
	}
	m := app.New(reg)
	m.Cursor = indexOf(reg, "gradle")
	initFile := filepath.Join(paths.Home(), ".gradle", "init.d", "keep-mirrors.gradle")

	applyPlan(t, planPreset(t, p, m, "aliyun"))
	got, err := os.ReadFile(initFile)
	if err != nil {
		t.Fatalf("init script was not created: %v", err)
	}
	body := string(got)
	for _, want := range []string{
		"// >>> keep-mirrors:gradle >>>",
		"https://maven.aliyun.com/repository/public",
		"https://maven.aliyun.com/repository/google",
		"https://maven.aliyun.com/repository/gradle-plugin",
		"beforeSettings",
		"dependencyResolutionManagement",
		"FAIL_ON_PROJECT_REPOS",
		"gradlePluginPortal()",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("init script is missing %q:\n%s", want, body)
		}
	}
	if st := p.Status(m.Ctx()); st.Current != "https://maven.aliyun.com/repository/public" {
		t.Errorf("status current = %q after apply", st.Current)
	}
	if plan := planPreset(t, p, m, "aliyun"); !plan.Empty() {
		t.Errorf("applying the same preset twice produced %d change(s)", plan.ChangeCount())
	}

	applyPlan(t, planPreset(t, p, m, "official"))
	back, err := os.ReadFile(initFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(back), "keep-mirrors") {
		t.Errorf("the managed block survived the official preset:\n%s", back)
	}
	st := p.Status(m.Ctx())
	if st.Current != "" {
		t.Errorf("status current = %q after restore", st.Current)
	}
	if st.Note != "" {
		t.Errorf("status note = %q after restore; the empty leftover file is not foreign content", st.Note)
	}
}

// TestGradleHonoursGradleUserHome mirrors the cargo plugin's CARGO_HOME rule:
// an inherited GRADLE_USER_HOME pointing at an existing directory is where
// Gradle actually reads init scripts, so that is where the file must go.
func TestGradleHonoursGradleUserHome(t *testing.T) {
	home := sandbox(t)

	reg, diag, err := loadRegistry()
	if err != nil {
		t.Fatalf("loadRegistry: %v", err)
	}
	reportBroken(diag)
	p, ok := reg.Get("gradle")
	if !ok {
		t.Fatal("gradle provider missing")
	}
	m := app.New(reg)
	m.Cursor = indexOf(reg, "gradle")

	custom := filepath.Join(home, "custom-gradle-home")
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRADLE_USER_HOME", custom)

	applyPlan(t, planPreset(t, p, m, "tencent"))
	if _, err := os.Stat(filepath.Join(custom, "init.d", "keep-mirrors.gradle")); err != nil {
		t.Fatalf("init script was not written under GRADLE_USER_HOME: %v", err)
	}
}
