import type { Cell, PromptRow, QuestionRow } from "../../api";

export function rankLabel(cell: Cell) {
  if (cell.status === "failed") return "Failed";
  if (cell.status === "no_answer") return "No answer";
  if (cell.mentioned) return cell.position ? `#${cell.position}` : "Named";
  return cell.cited ? "Linked" : "Not named";
}

/** Resolve a saved sample against the current check, in the user's filtered order. */
export function inspectAnswer(rows: Pick<PromptRow, "question">[], details: ReadonlyMap<number, QuestionRow>, id: number) {
  if (!id) return;
  for (const [index, { question }] of rows.entries()) {
    const row = details.get(question.id);
    if (!row) continue;
    const column = row.cells.findIndex((c) => c?.answer_ids.includes(id));
    const cell = row.cells[column];
    if (!cell) continue;

    // Stay in the same app if possible. Skip questions without saved answers.
    const neighbor = (step: number) => {
      for (let i = index + step; i >= 0 && i < rows.length; i += step) {
        const cells = details.get(rows[i].question.id)?.cells;
        const other = cells?.[column] ?? cells?.find(Boolean);
        if (other) return other.answer_id;
      }
    };
    return { index, row, column, cell, previous: neighbor(-1), next: neighbor(1) };
  }
}
