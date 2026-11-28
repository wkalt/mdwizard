import { baseKeymap, chainCommands, exitCode } from "prosemirror-commands";
import { redo, undo } from "prosemirror-history";
import { undoInputRule } from "prosemirror-inputrules";
import { liftListItem, sinkListItem } from "prosemirror-schema-list";
import type { Command } from "prosemirror-state";
import { goToNextCell } from "prosemirror-tables";
import { schema } from "../markdown/schema";
import { editLink, fenceToCode, insertBreak, splitItem, toggleBlock, toggles } from "./commands";

const item = schema.nodes.list_item;

// Tab in a code block is two spaces; elsewhere it must not leave the editor.
const tab: Command = (state, dispatch) => {
  if (state.selection.$from.parent.type.spec.code) dispatch?.(state.tr.insertText("  "));
  return true;
};

export function keys(askLink: (current: string) => string | null): Record<string, Command> {
  return {
    ...baseKeymap,
    Enter: chainCommands(fenceToCode, splitItem, baseKeymap.Enter),
    "Shift-Enter": chainCommands(exitCode, insertBreak),
    Backspace: chainCommands(undoInputRule, baseKeymap.Backspace),
    Tab: chainCommands(goToNextCell(1), sinkListItem(item), tab),
    "Shift-Tab": chainCommands(goToNextCell(-1), liftListItem(item), () => true),
    "Mod-z": undo,
    "Shift-Mod-z": redo,
    "Mod-y": redo,
    "Mod-b": toggles.strong,
    "Mod-i": toggles.em,
    "Mod-`": toggles.code,
    "Shift-Mod-x": toggles.strike,
    "Mod-k": editLink(askLink),
    "Mod-Alt-0": toggleBlock(schema.nodes.paragraph),
    "Mod-Alt-1": toggleBlock(schema.nodes.heading, { level: 1 }),
    "Mod-Alt-2": toggleBlock(schema.nodes.heading, { level: 2 }),
    "Mod-Alt-3": toggleBlock(schema.nodes.heading, { level: 3 }),
  };
}
