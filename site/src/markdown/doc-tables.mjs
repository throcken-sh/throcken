// SPDX-License-Identifier: Apache-2.0

// Two small changes to the tables in the docs (T-199):
//   1. Each table sits in a labelled group that takes keyboard focus, so a wide one scrolls sideways by
//      arrow key as well as by touch, and the table keeps its own row and column semantics.
//   2. A cell that starts with a release label (see /docs/) shows it as the same tag the start page uses.
// On phones site.css stacks the tables that hold labels. A stacked table loses its built-in roles in some
// browsers, so every table part also states its role.

const LABELS = new Map([
  ['In the package', 'live'],
  ['On main', 'main'],
  ['In our setup', 'ours'],
  ['Planned', 'plan'],
  ['Coming soon', 'plan'],
  ['Roadmap', 'plan'],
]);
const ROLES = { thead: 'rowgroup', tbody: 'rowgroup', tr: 'row', th: 'columnheader', td: 'cell' };

const el = (tagName, properties, children) => ({ type: 'element', tagName, properties, children });

/** Splits "Planned (an offline pilot only)" into its label and the rest; null when the text is not a label. */
export function splitLabel(text) {
  for (const [label, kind] of LABELS) {
    if (text === label) return { label, kind, rest: '' };
    if (text.startsWith(`${label} (`) || text.startsWith(`${label};`)) return { label, kind, rest: text.slice(label.length) };
  }
  return null;
}

const plugin = {
  name: 'throcken-doc-tables',
  element: [
    {
      filter: Object.keys(ROLES),
      visit(node, ctx) {
        ctx.setProperty(node, 'role', ROLES[node.tagName]);
      },
    },
    {
      filter: ['table'],
      visit(node, ctx) {
        const heads = ctx.textContent(node.children.find((c) => c.tagName === 'thead') ?? node).trim().split(/\s*\n\s*/);
        ctx.setProperty(node, 'role', 'table');
        ctx.wrapNode(node, el('div', { className: ['doc-table'], role: 'group', tabIndex: 0, ariaLabel: `Table: ${heads.join(', ')}` }, []));
      },
    },
    {
      filter: ['td'],
      visit(node, ctx) {
        const first = node.children[0];
        if (node.children.length !== 1 || first.type !== 'text') return;
        const found = splitLabel(first.value.trim());
        if (!found) return;
        const tag = el('span', { className: ['doc-tag', found.kind] }, [{ type: 'text', value: found.label }]);
        ctx.replaceNode(first, found.rest ? [tag, { type: 'text', value: found.rest.replace(/^;/, '') }] : tag);
      },
    },
  ],
};

/** Adds the plugin to the processor Astro already uses, as Starlight does, so no package is imported here. */
export function docTables() {
  return {
    name: 'throcken-doc-tables',
    hooks: {
      'astro:config:setup': ({ config }) => {
        config.markdown.processor.options.hastPlugins.push(plugin);
      },
    },
  };
}
