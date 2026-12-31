// SPDX-License-Identifier: Apache-2.0

import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { docTables } from './src/markdown/doc-tables.mjs';

// The deploy workflow overrides the public origin until the T-173 cutover.
const site = process.env.SITE_URL || 'https://throcken.dev';

// Starlight serves src/content/docs/ from the site root and has no docs-only base.
// Astro's base would also move the landing page (src/pages/index.astro) and the
// root 404. sync-docs.mjs writes the pages under src/content/docs/docs/, so the
// catch-all route serves them at /docs/ and the sidebar slugs include that prefix.
export default defineConfig({
  site,
  // The Harness page became the roadmap.
  redirects: { '/docs/harness': '/docs/roadmap/' },
  integrations: [
    docTables(),
    starlight({
      title: 'Throcken',
      description: 'Task claims and a merge gate for AI coding agents on Git.',
      favicon: '/favicon.svg',
      logo: {
        light: './src/assets/brand/mark/w-mark-light.svg',
        dark: './src/assets/brand/mark/w-mark-dark.svg',
        alt: '', // The adjacent title already names the product.
      },
      head: [
        { tag: 'link', attrs: { rel: 'icon', href: '/brand/logo/w-mark-favicon-light.svg', type: 'image/svg+xml', media: '(prefers-color-scheme: light)' } },
        { tag: 'link', attrs: { rel: 'icon', href: '/brand/logo/w-mark-favicon-dark.svg', type: 'image/svg+xml', media: '(prefers-color-scheme: dark)' } },
      ],
      disable404Route: true,
      // Head adds the privacy-first analytics, Footer the privacy link (T-164).
      components: {
        Head: './src/components/Head.astro',
        Footer: './src/components/Footer.astro',
      },
      customCss: ['./src/assets/brand/tokens.css', './src/styles/site.css'],
      sidebar: [
        // Two layers. The guide is for the person: setup, what to say to an agent and
        // what they will see. The reference is for technical readers and for agents.
        {
          label: 'Guide',
          items: [
            { label: 'Overview', slug: 'docs' },
            { label: 'Quick start', slug: 'docs/quick-start' },
            { label: 'Working with your agent', slug: 'docs/working-with-your-agent' },
            { label: 'Why Throcken', slug: 'docs/why-throcken' },
            { label: 'Project roles', slug: 'docs/hive' },
            { label: 'The rules', slug: 'docs/rules' },
            { label: 'Roadmap', slug: 'docs/roadmap' },
          ],
        },
        {
          label: 'Reference',
          items: [
            { label: 'For agents', slug: 'docs/agents' },
            { label: 'CLI', slug: 'docs/cli' },
            { label: 'Run the gate by hand', slug: 'docs/by-hand' },
            { label: 'Claims and leases', slug: 'docs/claims-and-leases' },
            { label: 'The gate', slug: 'docs/gate' },
            { label: 'Configuration', slug: 'docs/config' },
            { label: 'Using the Harness commands', slug: 'docs/using-the-harness' },
            { label: 'Troubleshooting', slug: 'docs/troubleshooting' },
            { label: 'Reputation', slug: 'docs/nectar' },
            { label: 'Quorum', slug: 'docs/quorum' },
            { label: 'Glossary', slug: 'docs/glossary' },
          ],
        },
        {
          label: 'Recipes',
          items: [
            { label: 'Overview', slug: 'docs/recipes' },
            { label: 'Claude Code agent teams', slug: 'docs/recipes/claude-code-agent-teams' },
            { label: 'Copilot cloud agent', slug: 'docs/recipes/copilot-cloud-agent' },
            { label: 'Gate-run receipts', slug: 'docs/recipes/gate-run-receipts' },
          ],
        },
      ],
    }),
  ],
});
