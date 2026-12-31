// SPDX-License-Identifier: Apache-2.0

// The entry for agents, in the llms.txt layout: one H1, a short summary, then lists of
// links. It points at the reference pages, so an agent reads those and not the guide
// written for people. scripts/check-links.mjs checks that every link here resolves.
import type { APIContext } from 'astro';

const repo = 'https://github.com/throcken-sh/throcken/blob/main/';

// [path or URL, title, note]
const first: [string, string, string][] = [
  ['/docs/agents/', 'For agents', 'what a worker and a coordinator may run, and what to leave to the person'],
  ['/docs/troubleshooting/', 'Troubleshooting', 'every failure line the gate, doctor and claim print, with exit code, cause and fix'],
  [repo + 'INSTALL-AGENT.md', 'Install Throcken (for agents)', 'install the command and set up the gate in a repository'],
];
const reference: [string, string, string][] = [
  ['/docs/cli/', 'CLI reference', 'every command, flag and exit code, and who runs each command'],
  ['/docs/claims-and-leases/', 'Claims and leases', 'what a claim holds, how a commit names its task and what the gate checks'],
  ['/docs/gate/', 'The gate', 'each check with the code that does it, approvers, limits and the calling workflow'],
  ['/docs/config/', 'Configuration', 'every key in .throcken/control/config.yaml'],
  ['/docs/using-the-harness/', 'Using the Harness commands', 'throcken rules, hook, launch lint, newrepo check, route and usage'],
  ['/docs/by-hand/', 'Run the gate by hand', 'a claim, a local check and a release as commands'],
  ['/docs/recipes/', 'Recipes', 'Claude Code agent teams, the Copilot cloud agent and gate-run receipts'],
  ['/docs/nectar/', 'Reputation', 'how merged work is scored'],
  ['/docs/quorum/', 'Quorum', 'priority rounds weighted by reputation'],
  ['/docs/glossary/', 'Glossary', 'the terms these pages use'],
  [repo + 'examples/agents-md-claims.md', 'Claims on GitHub issues with only gh', 'the cooperative claims section for AGENTS.md'],
];
const optional: [string, string, string][] = [
  ['/docs/working-with-your-agent/', 'Working with your agent', 'the guide written for the person you work for'],
  ['/docs/quick-start/', 'Quick start', 'the one-time setup a person does'],
  ['/docs/why-throcken/', 'Why Throcken', 'questions teams ask first'],
  ['/docs/hive/', 'Project roles', 'who plans, implements and approves'],
  ['/docs/rules/', 'The rules', 'how a repeated mistake becomes a check'],
  ['/docs/roadmap/', 'Roadmap', 'what works today and what is planned; do not present a planned part as available'],
];

export function GET({ site }: APIContext) {
  const origin = (site?.href ?? 'https://throcken.dev/').replace(/\/$/, '');
  const list = (rows: [string, string, string][]) =>
    rows.map(([href, title, note]) => `- [${title}](${href.startsWith('/') ? origin + href : href}): ${note}`).join('\n');
  const body = `# Throcken

> Throcken gives each task of a coding agent a claim: who holds it, which directories it may change and which branches may submit it. A required GitHub check, verify-leases-and-tiers, fails a pull request whose commits leave the claim. The command is \`throcken\`.

If you are an agent working in a repository that uses Throcken: read the repository's own AGENTS.md first, name your task in every commit subject (\`T-123: fix the parser\`), change only files under the directories of your claim, and never run \`throcken claim\` or \`throcken release\` for your own task. When the gate fails, find the printed line in Troubleshooting and report it. Do not work around a refusal.

## Read first

${list(first)}

## Reference

${list(reference)}

## Optional

${list(optional)}
`;
  return new Response(body, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
}
