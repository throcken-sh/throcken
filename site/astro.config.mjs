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
        {
          label: 'Start here',
          items: [
            { label: 'Overview', slug: 'docs' },
            { label: 'Quick start', slug: 'docs/quick-start' },
            { label: 'Why Throcken', slug: 'docs/why-throcken' },
          ],
        },
        {
          label: 'Rules and plans',
          items: [
            { label: 'Roadmap', slug: 'docs/roadmap' },
            { label: 'The rules', slug: 'docs/rules' },
            { label: 'Using the Harness commands', slug: 'docs/using-the-harness' },
          ],
        },
        {
          label: 'Claims and the gate',
          items: [
            { label: 'Project roles', slug: 'docs/hive' },
            { label: 'Claims and leases', slug: 'docs/claims-and-leases' },
            { label: 'The gate', slug: 'docs/gate' },
            { label: 'Reputation', slug: 'docs/nectar' },
            { label: 'Quorum', slug: 'docs/quorum' },
          ],
        },
        {
          label: 'Reference',
          items: [
            { label: 'Troubleshooting', slug: 'docs/troubleshooting' },
            { label: 'CLI', slug: 'docs/cli' },
            { label: 'Configuration', slug: 'docs/config' },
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
