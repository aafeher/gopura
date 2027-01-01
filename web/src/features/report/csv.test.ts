import { expect, test } from "vitest";

import { csvOf, separatorOf } from "./csv";

test("no cell is a formula, and every one stays in its place", () => {
  expect(
    csvOf(
      [
        ["=1+1", "+36", "-1", "@SUM(A1)", "\tx"],
        ['a "b"', "a,b", "a\nb", "", '=HYPERLINK("x","y")'],
      ],
      ",",
    ),
  ).toBe(
    "\uFEFF'=1+1,'+36,'-1,'@SUM(A1),'\tx\r\n" +
      '"a ""b""","a,b","a\nb",,"\'=HYPERLINK(""x"",""y"")"\r\n',
  );
});

test("a spreadsheet finds the cells in every language", () => {
  expect(separatorOf("en")).toBe(",");
  expect(separatorOf("hu")).toBe(";");
  expect(csvOf([["a;b", "c,d", "e"]], ";")).toBe('\uFEFF"a;b";"c,d";e\r\n');
});
