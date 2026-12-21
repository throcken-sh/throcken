// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"strings"
)

// NewrepoConfig is the newrepo: section (T-188). An absent section keeps
// the defaults: enforce true, gate check enabled, scaffold layout.
type NewrepoConfig struct {
	Enforce bool
	Gate    NewrepoGateConfig
	Drift   NewrepoDriftConfig
}

// NewrepoDriftConfig is newrepo.drift (T-189).
type NewrepoDriftConfig struct {
	Enabled bool
	// Scripts lists repo-relative drift script paths checked before the
	// config-drift and auth-drift name search.
	Scripts []string
}

// NewrepoGateConfig is newrepo.gate.
type NewrepoGateConfig struct {
	Enabled         bool
	Entry           []string
	Jobs            map[string][]string
	DeployJobs      map[string][]string
	Exempt          map[string]string
	Deploys         *bool
	NoDeployReason  string
	MergeGate       string
	ReleaseEvidence string
}

func defaultNewrepo() NewrepoConfig {
	return NewrepoConfig{
		Enforce: true,
		Gate:    NewrepoGateConfig{Enabled: true},
		Drift:   NewrepoDriftConfig{Enabled: true},
	}
}

func parseNewrepo(tree map[string]*node) (NewrepoConfig, error) {
	c := defaultNewrepo()
	n, ok := tree["newrepo"]
	if !ok {
		return c, nil
	}
	if !n.isMapping() {
		return c, invalid(n.line, "newrepo", "must be a mapping")
	}
	var err error
	for _, k := range sortedKeys(n.children) {
		child, p := n.children[k], "newrepo."+k
		switch k {
		case "enforce":
			c.Enforce, err = boolValue(p, child)
		case "gate":
			c.Gate, err = parseNewrepoGate(child, c.Gate)
		case "drift":
			c.Drift, err = parseNewrepoDrift(child, c.Drift)
		default:
			err = invalid(child.line, p, "unknown key")
		}
		if err != nil {
			return c, err
		}
	}
	if err := validateNewrepo(c, n.line); err != nil {
		return c, err
	}
	return c, nil
}

func parseNewrepoGate(n *node, cur NewrepoGateConfig) (NewrepoGateConfig, error) {
	if !n.isMapping() {
		return cur, invalid(n.line, "newrepo.gate", "must be a mapping")
	}
	var err error
	for _, k := range sortedKeys(n.children) {
		child, p := n.children[k], "newrepo.gate."+k
		switch k {
		case "enabled":
			cur.Enabled, err = boolValue(p, child)
		case "entry":
			cur.Entry, err = listValue(p, child)
		case "jobs":
			cur.Jobs, err = workflowJobMap(p, child)
		case "deploy_jobs":
			cur.DeployJobs, err = workflowJobMap(p, child)
		case "exempt":
			cur.Exempt, err = exemptMap(p, child)
		case "deploys":
			var v bool
			v, err = boolValue(p, child)
			if err == nil {
				cur.Deploys = &v
			}
		case "no_deploy_reason":
			cur.NoDeployReason, err = stringValue(p, child)
		case "merge_gate":
			cur.MergeGate, err = stringValue(p, child)
		case "release_evidence":
			cur.ReleaseEvidence, err = stringValue(p, child)
		default:
			err = invalid(child.line, p, "unknown key")
		}
		if err != nil {
			return cur, err
		}
	}
	return cur, nil
}

func parseNewrepoDrift(n *node, cur NewrepoDriftConfig) (NewrepoDriftConfig, error) {
	if !n.isMapping() {
		return cur, invalid(n.line, "newrepo.drift", "must be a mapping")
	}
	var err error
	for _, k := range sortedKeys(n.children) {
		child, p := n.children[k], "newrepo.drift."+k
		switch k {
		case "enabled":
			cur.Enabled, err = boolValue(p, child)
		case "scripts":
			cur.Scripts, err = listValue(p, child)
		default:
			err = invalid(child.line, p, "unknown key")
		}
		if err != nil {
			return cur, err
		}
	}
	return cur, nil
}

func workflowJobMap(path string, n *node) (map[string][]string, error) {
	if !n.isMapping() {
		return nil, invalid(n.line, path, "must be a mapping")
	}
	out := map[string][]string{}
	for _, wf := range sortedKeys(n.children) {
		child := n.children[wf]
		list, err := listValue(path+"."+wf, child)
		if err != nil {
			return nil, err
		}
		if len(list) == 0 {
			return nil, invalid(child.line, path+"."+wf, "must name at least one job")
		}
		for _, job := range list {
			if job == "" {
				return nil, invalid(child.line, path+"."+wf, "job names must be nonempty")
			}
		}
		out[wf] = list
	}
	return out, nil
}

func exemptMap(path string, n *node) (map[string]string, error) {
	if !n.isMapping() {
		return nil, invalid(n.line, path, "must be a mapping")
	}
	out := map[string]string{}
	for _, wf := range sortedKeys(n.children) {
		child := n.children[wf]
		if !child.isMapping() {
			return nil, invalid(child.line, path+"."+wf, "must be a mapping of job to reason")
		}
		for _, job := range sortedKeys(child.children) {
			reason, err := stringValue(path+"."+wf+"."+job, child.children[job])
			if err != nil {
				return nil, err
			}
			out[wf+":"+job] = reason
		}
	}
	return out, nil
}

func validateNewrepo(c NewrepoConfig, line int) error {
	if c.Gate.MergeGate != "" {
		wf, job, ok := strings.Cut(c.Gate.MergeGate, ":")
		if !ok || wf == "" || job == "" || strings.Contains(job, ":") {
			return invalid(line, "newrepo.gate.merge_gate", "must be workflow.yml:job")
		}
	}
	if c.Gate.ReleaseEvidence != "" && c.Gate.ReleaseEvidence != "external" {
		return invalid(line, "newrepo.gate.release_evidence", `must be "external" when set`)
	}
	for _, e := range c.Gate.Entry {
		if strings.HasPrefix(e, "npm:") {
			if strings.TrimPrefix(e, "npm:") == "" {
				return invalid(line, "newrepo.gate.entry", "npm: entry must name a script")
			}
			continue
		}
		if why := validProtectedPath(e); why != "" {
			return invalid(line, "newrepo.gate.entry", "%s", why)
		}
	}
	for _, e := range c.Drift.Scripts {
		if why := validProtectedPath(e); why != "" {
			return invalid(line, "newrepo.drift.scripts", "%s", why)
		}
	}
	for wf := range c.Gate.Jobs {
		if why := workflowFileName(wf); why != "" {
			return invalid(line, "newrepo.gate.jobs", "%s", why)
		}
	}
	for wf := range c.Gate.DeployJobs {
		if why := workflowFileName(wf); why != "" {
			return invalid(line, "newrepo.gate.deploy_jobs", "%s", why)
		}
	}
	for key := range c.Gate.Exempt {
		wf, job, ok := strings.Cut(key, ":")
		if !ok || workflowFileName(wf) != "" || job == "" {
			return invalid(line, "newrepo.gate.exempt", "keys must be workflow.yml and a job name")
		}
	}
	return nil
}

func workflowFileName(name string) string {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, `\`) {
		return fmt.Sprintf("workflow name %q must be a file name", name)
	}
	if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
		return fmt.Sprintf("workflow name %q must end in .yml or .yaml", name)
	}
	return ""
}
