package ci

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Job is one job of a pipeline, with extends and default applied.
type Job struct {
	Name         string
	Stage        string
	Needs        []string
	When         string // on_success unless the file says otherwise
	AllowFailure bool
	Config       map[string]any  // every keyword after extends and default are applied
	optional     map[string]bool // needs entries marked optional: true
}

// Plan is the pipeline a file would create for one ref. Errors is non-empty when the file is
// invalid or no job can run as written; Jobs are in stage order, then file order.
type Plan struct {
	Errors []string
	Stages []string
	Jobs   []Job
	Skip   bool   // workflow:rules say no pipeline for this ref
	Name   string // workflow:name with its variables expanded
}

// BuildPlan expands content into jobs. vars are the predefined variables used by rules:if, only
// and except; variables: from the file are added underneath them. Each job's Config["variables"]
// holds the global variables with the job's own on top.
func BuildPlan(content string, local LocalFile, vars map[string]string, opts ...Option) Plan {
	l := parse(content, local, opts...)
	if len(l.res.Errors) > 0 {
		return Plan{Errors: l.res.Errors}
	}
	stages := l.stage
	if stages == nil {
		stages = defaultStages
	}
	all := append(append([]string{".pre"}, stages...), ".post")

	var global any
	if l.vars != nil {
		_ = l.vars.Decode(&global)
	}
	fileVars := VarsOf(global)

	var flow struct {
		Name  string
		Rules []map[string]any
	}
	if l.flow != nil {
		_ = l.flow.Decode(&flow)
	}
	if len(flow.Rules) > 0 {
		env := Resolve(nil, fileVars)
		for k, v := range vars {
			env[k] = v
		}
		chosen := -1
		for i, r := range flow.Rules {
			if cond, ok := r["if"].(string); ok {
				if e, err := Compile(cond); err != nil || !e(env) {
					continue
				}
			}
			chosen = i
			break
		}
		if chosen < 0 || flow.Rules[chosen]["when"] == "never" {
			return Plan{Skip: true, Stages: all}
		}
		for k, v := range VarsOf(flow.Rules[chosen]["variables"]) {
			fileVars[k] = v
		}
	}
	plan := Plan{}
	if flow.Name != "" {
		env := Resolve(nil, fileVars)
		for k, v := range vars {
			env[k] = v
		}
		plan.Name = strings.TrimSpace(Resolve(env, map[string]string{"": flow.Name})[""])
	}

	byName := map[string]*yaml.Node{}
	for _, j := range l.jobs {
		byName[j.name] = j.node
	}
	defaults := map[string]any{}
	for k, n := range l.globs {
		var v any
		_ = n.Decode(&v)
		defaults[k] = v
	}
	if l.deflt != nil {
		var block map[string]any
		_ = l.deflt.Decode(&block)
		for k, v := range block {
			defaults[k] = v
		}
	}

	plan.Stages = all
	expanded := map[string][]string{} // a parallel job's name -> the names it expanded to
	for _, j := range l.jobs {
		if strings.HasPrefix(j.name, ".") {
			continue
		}
		cfg := merged(j.name, byName, nil)
		for k, v := range defaults {
			if _, set := cfg[k]; !set && defaultable[k] {
				cfg[k] = v
			}
		}
		jobVars := map[string]any{}
		for k, v := range fileVars {
			jobVars[k] = v
		}
		own, _ := cfg["variables"].(map[string]any)
		for k, v := range own {
			jobVars[k] = v
		}
		if len(jobVars) > 0 {
			cfg["variables"] = jobVars
		}
		env := Resolve(nil, VarsOf(jobVars))
		for k, v := range vars {
			env[k] = v
		}
		include, when, err := decide(cfg, env)
		if err != nil {
			plan.Errors = append(plan.Errors, fmt.Sprintf("jobs:%s:%s", j.name, err))
			continue
		}
		if !include {
			continue
		}
		job := Job{Name: j.name, Stage: "test", When: "on_success", Config: cfg}
		job.Needs, job.optional = needsOf(cfg["needs"])
		if s, ok := cfg["stage"].(string); ok {
			job.Stage = s
		}
		if when != "" {
			job.When = when
		}
		job.AllowFailure = allowFailure(cfg["allow_failure"], job.When)
		copies := expandParallel(job, j.node)
		if len(copies) > 0 {
			for _, c := range copies {
				expanded[j.name] = append(expanded[j.name], c.Name)
			}
			plan.Jobs = append(plan.Jobs, copies...)
		} else {
			plan.Jobs = append(plan.Jobs, job)
		}
	}
	for i := range plan.Jobs {
		plan.Jobs[i].Needs, plan.Jobs[i].optional = expandNeeds(plan.Jobs[i].Needs, plan.Jobs[i].optional, expanded)
		if deps, ok := plan.Jobs[i].Config["dependencies"].([]any); ok {
			var out []any
			for _, d := range deps {
				if names, ok := expanded[fmt.Sprint(d)]; ok {
					for _, n := range names {
						out = append(out, n)
					}
				} else {
					out = append(out, d)
				}
			}
			plan.Jobs[i].Config = withKey(plan.Jobs[i].Config, "dependencies", out)
		}
	}
	slices.SortStableFunc(plan.Jobs, func(a, b Job) int { return slices.Index(all, a.Stage) - slices.Index(all, b.Stage) })
	planned := map[string]bool{}
	for _, j := range plan.Jobs {
		planned[j.Name] = true
	}
	for _, j := range plan.Jobs {
		for _, n := range j.Needs {
			if !planned[n] && !j.optional[n] {
				plan.Errors = append(plan.Errors, fmt.Sprintf("'%s' job needs '%s' job, but '%s' does not exist in the pipeline", j.Name, n, n))
			}
		}
	}
	return plan
}

// defaultable are the keywords a default: block may supply to jobs that do not set them.
var defaultable = map[string]bool{
	"before_script": true, "after_script": true, "image": true, "services": true, "cache": true, "artifacts": true,
	"retry": true, "timeout": true, "tags": true, "interruptible": true,
}

// merged returns a job's keys with everything it extends applied underneath: maps merge
// key by key, anything else is replaced by the child. The caller has linted the file, so
// extends cannot be unknown or circular.
func merged(name string, byName map[string]*yaml.Node, seen []string) map[string]any {
	var own map[string]any
	_ = byName[name].Decode(&own)
	if own == nil || slices.Contains(seen, name) {
		return map[string]any{}
	}
	var bases []string
	switch e := own["extends"].(type) {
	case string:
		bases = []string{e}
	case []any:
		for _, b := range e {
			bases = append(bases, fmt.Sprint(b))
		}
	}
	out := map[string]any{}
	for _, b := range bases {
		out = deepMerge(out, merged(b, byName, append(seen, name)))
	}
	return deepMerge(out, own)
}

func deepMerge(base, over map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		if bm, ok := out[k].(map[string]any); ok {
			if vm, ok := v.(map[string]any); ok {
				out[k] = deepMerge(bm, vm)
				continue
			}
		}
		out[k] = v
	}
	return out
}

// decide applies rules:, then only:/except:, and returns whether the job is in the pipeline
// and the when: the matching rule asks for, if any.
func decide(cfg map[string]any, env map[string]string) (include bool, when string, err error) {
	if rules, ok := cfg["rules"].([]any); ok {
		for _, r := range rules {
			rule, _ := r.(map[string]any)
			if cond, ok := rule["if"].(string); ok {
				e, cerr := Compile(cond)
				if cerr != nil {
					return false, "", fmt.Errorf("rules:rule if invalid expression syntax")
				}
				if !e(env) {
					continue
				}
			}
			w, _ := rule["when"].(string)
			if w == "never" {
				return false, "", nil
			}
			return true, w, nil
		}
		return false, "", nil
	}
	ref := env["CI_COMMIT_REF_NAME"]
	isTag := env["CI_COMMIT_TAG"] != ""
	if only, ok := cfg["only"]; ok && !refMatches(only, ref, isTag) {
		return false, "", nil
	}
	if except, ok := cfg["except"]; ok && refMatches(except, ref, isTag) {
		return false, "", nil
	}
	return true, "", nil
}

// refMatches evaluates a simple only:/except: list: ref names, /regex/, branches, tags.
func refMatches(v any, ref string, isTag bool) bool {
	items, ok := v.([]any)
	if !ok {
		if m, isMap := v.(map[string]any); isMap {
			items, _ = m["refs"].([]any)
		} else {
			items = []any{v}
		}
	}
	for _, it := range items {
		s := fmt.Sprint(it)
		switch {
		case s == "branches" && !isTag, s == "tags" && isTag, s == ref:
			return true
		case len(s) > 2 && strings.HasPrefix(s, "/") && strings.HasSuffix(s, "/"):
			if re, err := regexp.Compile(s[1 : len(s)-1]); err == nil && re.MatchString(ref) {
				return true
			}
		}
	}
	return false
}

func needsOf(v any) (out []string, optional map[string]bool) {
	optional = map[string]bool{}
	items, _ := v.([]any)
	for _, it := range items {
		switch n := it.(type) {
		case string:
			out = append(out, n)
		case map[string]any:
			if _, cross := n["project"]; !cross {
				if job, ok := n["job"].(string); ok {
					out = append(out, job)
					optional[job] = n["optional"] == true
				}
			}
		}
	}
	return out, optional
}

// NoArtifacts names the jobs a needs: list takes no artifacts from (needs:artifacts: false).
func NoArtifacts(needs any) map[string]bool {
	out := map[string]bool{}
	items, _ := needs.([]any)
	for _, it := range items {
		if n, ok := it.(map[string]any); ok && n["artifacts"] == false {
			if job, ok := n["job"].(string); ok {
				out[job] = true
			}
		}
	}
	return out
}

func allowFailure(v any, when string) bool {
	switch a := v.(type) {
	case bool:
		return a
	case map[string]any:
		return a["exit_codes"] != nil
	}
	return when == "manual"
}

// VarsOf reads a variables: block: plain values, or {value: ...} entries.
func VarsOf(block any) map[string]string {
	out := map[string]string{}
	m, _ := block.(map[string]any)
	for k, v := range m {
		if mv, ok := v.(map[string]any); ok {
			v = mv["value"]
		}
		out[k] = fmt.Sprint(v)
	}
	return out
}

// Resolve returns preset plus layer with $VAR, ${VAR} and $$ expanded in layer's values. Names that
// are not set expand to empty, as on GitLab. preset values are used as they are.
func Resolve(preset, layer map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range preset {
		out[k] = v
	}
	with := func(seen map[string]bool, name string) map[string]bool {
		n := map[string]bool{name: true}
		for k := range seen {
			n[k] = true
		}
		return n
	}
	var expand func(s string, seen map[string]bool) string
	expand = func(s string, seen map[string]bool) string {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] != '$' || i+1 == len(s) {
				b.WriteByte(s[i])
				continue
			}
			name, end := "", i+1
			switch c := s[i+1]; {
			case c == '$':
				b.WriteByte('$')
				i++
				continue
			case c == '{':
				if e := strings.IndexByte(s[i:], '}'); e > 0 {
					name, end = s[i+2:i+e], i+e
				}
			case c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
				for end < len(s) && (s[end] == '_' || s[end] >= 'A' && s[end] <= 'Z' || s[end] >= 'a' && s[end] <= 'z' || s[end] >= '0' && s[end] <= '9') {
					end++
				}
				name, end = s[i+1:end], end-1
			}
			if name == "" {
				b.WriteByte('$')
				continue
			}
			i = end
			if raw, ok := layer[name]; ok && !seen[name] {
				b.WriteString(expand(raw, with(seen, name)))
			} else if v, ok := preset[name]; ok {
				b.WriteString(v)
			}
		}
		return b.String()
	}
	for k, v := range layer {
		out[k] = expand(v, map[string]bool{k: true})
	}
	return out
}

func withKey(cfg map[string]any, k string, v any) map[string]any {
	out := maps.Clone(cfg)
	out[k] = v
	return out
}

// expandNeeds replaces a needs entry naming a parallel job with all the jobs it expanded to.
func expandNeeds(needs []string, optional map[string]bool, expanded map[string][]string) ([]string, map[string]bool) {
	var out []string
	for _, n := range needs {
		names, ok := expanded[n]
		if !ok {
			out = append(out, n)
			continue
		}
		for _, e := range names {
			out = append(out, e)
			if optional[n] {
				optional[e] = true
			}
		}
	}
	return out, optional
}

// expandParallel makes one job per parallel: N copy or parallel:matrix combination, or nil when
// the job is not parallel. Each copy gets CI_NODE_INDEX, CI_NODE_TOTAL and its matrix variables.
func expandParallel(job Job, node *yaml.Node) []Job {
	var combos []combo
	switch par := job.Config["parallel"].(type) {
	case int:
		if par < 2 {
			return nil
		}
		for i := 1; i <= par; i++ {
			combos = append(combos, combo{fmt.Sprintf("%s %d/%d", job.Name, i, par), nil})
		}
	case map[string]any:
		for _, entry := range matrixEntries(node, par["matrix"]) {
			combos = append(combos, product(job.Name, entry)...)
		}
	}
	if len(combos) == 0 {
		return nil
	}
	out := make([]Job, 0, len(combos))
	for i, c := range combos {
		cp := job
		cp.Name = c.label
		vars := map[string]any{}
		own, _ := job.Config["variables"].(map[string]any)
		for k, v := range own {
			vars[k] = v
		}
		for k, v := range c.vars {
			vars[k] = v
		}
		vars["CI_NODE_INDEX"], vars["CI_NODE_TOTAL"] = strconv.Itoa(i+1), strconv.Itoa(len(combos))
		cp.Config = withKey(job.Config, "variables", vars)
		delete(cp.Config, "parallel")
		out = append(out, cp)
	}
	return out
}

type combo struct {
	label string
	vars  map[string]string
}

type matrixEntry struct {
	keys []string
	vals map[string][]string
}

// matrixEntries reads parallel:matrix with its variables in the order the file declares them,
// which names the jobs. It reads the job's yaml when it can and the merged config otherwise.
func matrixEntries(node *yaml.Node, merged any) []matrixEntry {
	var out []matrixEntry
	scalarsOf := func(n *yaml.Node) []string {
		if n.Kind == yaml.SequenceNode {
			return scalars(n)
		}
		return []string{n.Value}
	}
	if par := value(node, "parallel"); par != nil {
		if m := value(par, "matrix"); m != nil {
			for _, e := range m.Content {
				me := matrixEntry{vals: map[string][]string{}}
				for i := 0; i+1 < len(e.Content); i += 2 {
					me.keys = append(me.keys, e.Content[i].Value)
					me.vals[e.Content[i].Value] = scalarsOf(e.Content[i+1])
				}
				out = append(out, me)
			}
			return out
		}
	}
	list, _ := merged.([]any)
	for _, e := range list {
		m, _ := e.(map[string]any)
		me := matrixEntry{vals: map[string][]string{}}
		for k, v := range m {
			me.keys = append(me.keys, k)
			if vs, ok := v.([]any); ok {
				for _, x := range vs {
					me.vals[k] = append(me.vals[k], fmt.Sprint(x))
				}
			} else {
				me.vals[k] = []string{fmt.Sprint(v)}
			}
		}
		slices.Sort(me.keys)
		out = append(out, me)
	}
	return out
}

// product lists every combination of one entry's values, the first variable changing slowest.
func product(name string, e matrixEntry) []combo {
	out := []combo{{vars: map[string]string{}}}
	for _, k := range e.keys {
		var next []combo
		for _, c := range out {
			for _, v := range e.vals[k] {
				nv := maps.Clone(c.vars)
				nv[k] = v
				next = append(next, combo{vars: nv})
			}
		}
		out = next
	}
	for i := range out {
		var vals []string
		for _, k := range e.keys {
			vals = append(vals, out[i].vars[k])
		}
		out[i].label = name + ": [" + strings.Join(vals, ", ") + "]"
	}
	return out
}
