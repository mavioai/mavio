import { create } from "@bufbuild/protobuf";
import { PinyinCandidateSchema } from "@mavio/proto/mavio/library/v1/item_pb";
import { describe, expect, it } from "vitest";

import { pinyinCandidatesFor } from "./pinyin.ts";

const candidate = (text: string, consumed: number) => create(PinyinCandidateSchema, { text, consumed });

describe("pinyinCandidatesFor", () => {
  const answer = { input: "yyss", candidates: [candidate("银翼杀手", 4), candidate("银翼", 2), candidate("一", 1)] };
  it("keeps every candidate of the input or a start of it", () => {
    expect(pinyinCandidatesFor("yyss", answer).map((c) => c.text)).toEqual(["银翼杀手", "银翼", "一"]);
    expect(pinyinCandidatesFor("yyssa", answer)).toHaveLength(3);
  });
  it("keeps those that fit an input deleted from", () => {
    expect(pinyinCandidatesFor("yys", answer).map((c) => c.text)).toEqual(["银翼", "一"]);
  });
  it("has none for other input or none", () => {
    expect(pinyinCandidatesFor("fa", answer)).toEqual([]);
    expect(pinyinCandidatesFor("", answer)).toEqual([]);
    expect(pinyinCandidatesFor("yy", undefined)).toEqual([]);
  });
});
