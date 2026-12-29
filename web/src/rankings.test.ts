import assert from "node:assert/strict";
import { test } from "node:test";
import type { Cell, QuestionRow } from "./api";
import { inspectAnswer, rankLabel } from "./pages/results/rankings.ts";

function cell(...ids: number[]): Cell {
  return {
    answer_id: ids[0], answer_ids: ids, answered: ids.length, named: ids.length,
    position: 2, mentioned: true, cited: false, outcome: "unchanged", status: "ok",
  };
}

function row(id: number, ...cells: (Cell | null)[]): QuestionRow {
  const count = cells.filter(Boolean).length;
  return {
    question: { id, text: `Question ${id}`, group: "", counts_in_scores: true },
    cells, named: count, answered: count, cited: 0, best_position: count ? 2 : null,
    gained: 0, lost: 0, moved: 0,
  };
}

test("rank labels distinguish an unranked mention, a citation and a missing answer", () => {
  const c = cell(1);
  assert.equal(rankLabel(c), "#2");
  assert.equal(rankLabel({ ...c, position: null }), "Named");
  assert.equal(rankLabel({ ...c, mentioned: false, position: null, cited: true }), "Linked");
  assert.equal(rankLabel({ ...c, mentioned: false, position: null }), "Not named");
  assert.equal(rankLabel({ ...c, status: "failed" }), "Failed");
  assert.equal(rankLabel({ ...c, status: "no_answer" }), "No answer");
});

test("the inspector finds later samples and follows visible questions in display order", () => {
  const rows = [row(3, cell(31), cell(32)), row(1, null, cell(12, 13)), row(4, null, null), row(2, cell(21), null)];
  const details = new Map(rows.map(r => [r.question.id, r]));
  const selected = inspectAnswer(rows, details, 13);
  assert.equal(selected?.index, 1);
  assert.equal(selected?.column, 1);
  assert.equal(selected?.previous, 32);
  assert.equal(selected?.next, 21);
  assert.equal(inspectAnswer(rows, details, 31)?.previous, undefined);
  assert.equal(inspectAnswer(rows, details, 21)?.next, undefined);
  assert.equal(inspectAnswer(rows.slice(2), details, 13), undefined);
  assert.equal(inspectAnswer(rows, details, 999), undefined);
  assert.equal(inspectAnswer(rows, new Map(), 13), undefined);
});
