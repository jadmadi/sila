package goals

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"time"
)

// GoalTemplateData contains metadata exposed to repository goal templates.
// Slice fields (DependsOn, Personas, FilesToTouch, Invariants, Tasks) support range iteration.
// Pre-joined string counterparts (DependsOnStr, PersonasStr) support direct scalar embedding.
type GoalTemplateData struct {
	Slug           string            // Normalized goal identifier
	Title          string            // Human-readable title
	Description    string            // Brief description
	Mode           string            // Execution mode label (Independent or Dependent)
	IsIndependent  bool              // True when goal has no prerequisites
	DependsOn      []string          // Prerequisite goal slugs for range iteration
	DependsOnStr   string            // Comma-separated prerequisite slugs, or "none"
	Sequence       int               // Execution order sequence index
	Shape          string            // Task shape (ship or scout)
	Tier           string            // Roadmap tier (immediate, roadmap, nice-to-have, wont-fix)
	MemoryProtocol string            // required or legacy
	Personas       []string          // Assigned persona slugs for range iteration
	PersonasStr    string            // Comma-separated persona slugs
	Status         string            // Lifecycle status (pending or implemented)
	Commit         string            // Verifying git commit hash if closed
	FilesToTouch   []string          // Declared file paths to touch for range iteration
	Invariants     []string          // Architectural invariants for range iteration
	Tasks          []string          // Scaffolding tasks for range iteration
	Custom         map[string]string // Detected header conventions, e.g. LastTouchBase
	HeaderLines    []string          // Detected header lines for the default template
	Date           string            // Scaffolding date (YYYY-MM-DD)
	Year           int               // UTC year
	Month          int               // UTC month (1-12)
	Day            int               // UTC day (1-31)
}

func defaultTemplateFuncs() template.FuncMap {
	return template.FuncMap{
		"lower": strings.ToLower,
		"upper": strings.ToUpper,
		"trim":  strings.TrimSpace,
		"join":  strings.Join,
	}
}

// BuildGoalTemplateData constructs template data from CreateGoalParams and derived metadata.
func BuildGoalTemplateData(params CreateGoalParams, slug, title, desc string, isIndep bool, commitSha string, isImplemented bool) GoalTemplateData {
	mode := "Independent (disjoint, parallelizable)"
	if !isIndep {
		mode = "Dependent (requires prerequisite goals)"
	}

	depStr := "none"
	if len(params.DependsOn) > 0 {
		depStr = strings.Join(params.DependsOn, ", ")
	}

	shapeVal := params.Shape
	if shapeVal == "" {
		shapeVal = "ship"
	}

	now := time.Now().UTC()

	var personasStr string
	if len(params.Personas) > 0 {
		personasStr = strings.Join(params.Personas, ", ")
	}

	status := "pending"
	memoryProtocol := "required"
	if isImplemented {
		status = "implemented"
		memoryProtocol = "legacy"
	}

	return GoalTemplateData{
		Slug:           slug,
		Title:          title,
		Description:    desc,
		Mode:           mode,
		IsIndependent:  isIndep,
		DependsOn:      params.DependsOn,
		DependsOnStr:   depStr,
		Sequence:       params.Sequence,
		Shape:          shapeVal,
		Tier:           NormalizeTier(params.Tier),
		MemoryProtocol: memoryProtocol,
		Personas:       params.Personas,
		PersonasStr:    personasStr,
		Status:         status,
		Commit:         commitSha,
		FilesToTouch:   params.FilesToTouch,
		Invariants:     params.Invariants,
		Tasks:          params.Tasks,
		Date:           now.Format("2006-01-02"),
		Year:           now.Year(),
		Month:          int(now.Month()),
		Day:            now.Day(),
	}
}

// FindGoalTemplate discovers custom goal template files from repository directories or explicit templateDir.
// targetFile is typically "goal.md", "facts.md", or "plan.md".
func FindGoalTemplate(rootDir, customDir, targetFile string) (string, error) {
	candidates := []string{
		targetFile,
		targetFile + ".tmpl",
		strings.TrimSuffix(targetFile, ".md") + ".tmpl",
	}

	if customDir != "" {
		resolvedCustom := customDir
		if !filepath.IsAbs(resolvedCustom) {
			resolvedCustom = filepath.Join(rootDir, customDir)
		}
		// If customDir directly points to a file, verify matching base
		fi, err := os.Stat(resolvedCustom)
		if err == nil && !fi.IsDir() {
			base := filepath.Base(resolvedCustom)
			for _, cand := range candidates {
				if strings.EqualFold(base, cand) {
					return resolvedCustom, nil
				}
			}
			return "", nil
		}
		for _, cand := range candidates {
			p := filepath.Join(resolvedCustom, cand)
			if fileExists(p) {
				return p, nil
			}
		}
		return "", nil
	}

	searchDirs := []string{
		filepath.Join(rootDir, ".sila", "templates", "goals"),
		filepath.Join(rootDir, ".sila", "templates"),
		filepath.Join(rootDir, ".github", "sila", "templates"),
		filepath.Join(rootDir, "templates", "goals"),
	}

	for _, dir := range searchDirs {
		for _, cand := range candidates {
			p := filepath.Join(dir, cand)
			if fileExists(p) {
				return p, nil
			}
		}
	}

	return "", nil
}

// RenderTemplateFile loads a template file and renders it with GoalTemplateData.
func RenderTemplateFile(path string, data GoalTemplateData) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read template file %s: %w", path, err)
	}

	tmpl, err := template.New(filepath.Base(path)).Funcs(defaultTemplateFuncs()).Parse(string(content))
	if err != nil {
		return "", fmt.Errorf("parse template %s: %w", path, err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute template %s: %w", path, err)
	}

	return buf.String(), nil
}

var (
	headerConventionRE = regexp.MustCompile(`^([A-Z][A-Za-z0-9 ]{1,40}):[ \t]*(.+)$`)
	headerDateRE       = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

var headerDenylist = map[string]bool{
	"mode": true, "depends on": true, "sequence": true, "shape": true,
	"tier": true, "memory protocol": true, "status": true, "commit": true,
	"files to touch": true, "priority": true, "owner": true, "personas": true,
	"review squad": true, "blocked by": true, "title": true,
}

// DetectGoalHeaderConventions scans up to five existing goal packages for a
// header line that appears in at least two of them. It returns template keys
// and ready-to-inject lines. Date-like headers are filled with today.
func DetectGoalHeaderConventions(rootDir, excludeSlug string) (map[string]string, []string) {
	goalsDir := filepath.Join(resolveGoalsRootDir(rootDir), "goals")
	entries, err := os.ReadDir(goalsDir)
	if err != nil {
		return nil, nil
	}
	counts := map[string]int{}
	samples := map[string]string{}
	scanned := 0
	for _, e := range entries {
		if !e.IsDir() || e.Name() == excludeSlug {
			continue
		}
		if scanned >= 5 {
			break
		}
		data, err := os.ReadFile(filepath.Join(goalsDir, e.Name(), "goal.md"))
		if err != nil {
			continue
		}
		scanned++
		inManaged := false
		for _, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "<!-- sila:begin") {
				inManaged = true
				continue
			}
			if strings.HasPrefix(trimmed, "<!-- sila:end -->") {
				inManaged = false
				continue
			}
			if inManaged {
				continue
			}
			m := headerConventionRE.FindStringSubmatch(trimmed)
			if len(m) != 3 {
				continue
			}
			key := strings.TrimSpace(m[1])
			if headerDenylist[strings.ToLower(key)] {
				continue
			}
			counts[key]++
			if _, ok := samples[key]; !ok {
				samples[key] = strings.TrimSpace(m[2])
			}
		}
	}
	if len(counts) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(counts))
	for key, n := range counts {
		if n >= 2 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return nil, nil
	}
	custom := map[string]string{}
	var lines []string
	today := time.Now().UTC().Format("2006-01-02")
	for _, key := range keys {
		value := samples[key]
		lower := strings.ToLower(key)
		if headerDateRE.MatchString(value) || strings.Contains(lower, "date") || strings.Contains(lower, "touch base") {
			value = today
		}
		custom[normalizeHeaderKey(key)] = value
		lines = append(lines, key+": "+value)
	}
	return custom, lines
}

func normalizeHeaderKey(key string) string {
	var b strings.Builder
	for _, word := range strings.Fields(key) {
		if word == "" {
			continue
		}
		b.WriteString(strings.ToUpper(word[:1]))
		b.WriteString(word[1:])
	}
	return b.String()
}
