// SPDX-License-Identifier: Apache-2.0

// Each table in the docs sits in a labelled group that takes keyboard focus, so a wide one scrolls sideways by
// arrow key as well as by touch. Every table part also states its role, so a table keeps its semantics in
// every browser (T-199).

const ROLES = { thead: 'rowgroup', tbody: 'rowgroup', tr: 'row', th: 'columnheader', td: 'cell' };

const el = (tagName, properties, children) => ({ type: 'element', tagName, properties, children });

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
