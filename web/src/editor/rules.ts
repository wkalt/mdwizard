import { InputRule, inputRules, textblockTypeInputRule, wrappingInputRule } from "prosemirror-inputrules";
import type { MarkType } from "prosemirror-model";
import type { Plugin } from "prosemirror-state";
import { schema } from "../markdown/schema";
import { afterRule } from "./commands";

const { nodes, marks } = schema;

/**
 * Typing markdown turns into what it means: "# " starts a heading, "**x**"
 * makes x bold. pattern must capture what precedes the opening marker and
 * then the text between the markers.
 */
function markRule(pattern: RegExp, type: MarkType): InputRule {
  return new InputRule(pattern, (state, match, start, end) => {
    const [, lead, body] = match;
    const from = start + lead.length;
    if (state.doc.resolve(from).parent.type.spec.code) return null;
    const tr = state.tr.replaceWith(from, end, schema.text(body, [type.create()]));
    return tr.removeStoredMark(type);
  });
}

const rule = new InputRule(/^(?:---|\*\*\*|___)$/, (state, _match, start, end) => {
  const $start = state.doc.resolve(start);
  if ($start.parent.type !== nodes.paragraph || $start.depth !== 1) return null;
  const tr = state.tr.replaceRangeWith($start.before(), end + 1, nodes.horizontal_rule.create());
  afterRule(tr, $start.before());
  return tr;
});

// "[ ] " or "[x] " at the start of a list item makes it a task.
const task = new InputRule(/^\[([ xX])\]\s$/, (state, match, start, end) => {
  const $start = state.doc.resolve(start);
  const item = $start.node(-1);
  if (item?.type !== nodes.list_item || $start.index(-1) !== 0) return null;
  const tr = state.tr.delete(start, end);
  return tr.setNodeMarkup($start.before(-1), undefined, { ...item.attrs, checked: match[1] !== " " });
});

// Typing [text](address) makes a link, and ![alt](address) an image.
const link = new InputRule(/(^|[^!\\])\[([^\]]+)\]\(([^)\s]+)\)$/, (state, match, start, end) => {
  const [, lead, text, href] = match;
  if (state.doc.resolve(start).parent.type.spec.code) return null;
  return state.tr.replaceWith(start + lead.length, end, schema.text(text, [marks.link.create({ href })]));
});

const image = new InputRule(/!\[([^\]]*)\]\(([^)\s]+)\)$/, (state, match, start, end) => {
  if (state.doc.resolve(start).parent.type.spec.code) return null;
  return state.tr.replaceWith(start, end, nodes.image.create({ alt: match[1], src: match[2] }));
});

/*
A web address followed by a space becomes a link, as GFM reads it. Without
this the address would be written to the file escaped, to keep it the plain
text the editor was showing. Punctuation after the address is not part of it.
*/
const address = new InputRule(/(^|\s)(https?:\/\/[^\s<]*[^\s<.,;:!?)\]'"])[.,;:!?)\]'"]*\s$/, (state, match, start, end) => {
  const [, lead, url] = match;
  const from = start + lead.length;
  const $from = state.doc.resolve(from);
  if ($from.parent.type.spec.code || marks.link.isInSet($from.marksAcross(state.doc.resolve(end)) ?? [])) return null;
  return state.tr.addMark(from, from + url.length, marks.link.create({ href: url })).insertText(" ", end);
});

export function rules(): Plugin {
  return inputRules({
    rules: [
      textblockTypeInputRule(/^(#{1,6})\s$/, nodes.heading, (m) => ({ level: m[1].length })),
      wrappingInputRule(/^\s*>\s$/, nodes.blockquote),
      wrappingInputRule(/^\s*[-+*]\s$/, nodes.bullet_list),
      wrappingInputRule(
        /^(\d+)[.)]\s$/,
        nodes.ordered_list,
        (m) => ({ start: Number(m[1]) }),
        (m, node) => node.childCount + node.attrs.start === Number(m[1]),
      ),
      textblockTypeInputRule(/^```([\w+#.-]*)\s$/, nodes.code_block, (m) => ({ info: m[1] })),
      rule,
      task,
      image,
      link,
      address,
      markRule(/(^|[\s(])\*\*([^*\s][^*]*?)\*\*$/, marks.strong),
      markRule(/(^|[\s(])\*([^*\s][^*]*?)\*$/, marks.em),
      markRule(/(^|[\s(])_([^_\s][^_]*?)_$/, marks.em),
      markRule(/(^|[\s(])~~([^~\s][^~]*?)~~$/, marks.strike),
      markRule(/(^|[^`])`([^`]+)`$/, marks.code),
    ],
  });
}
