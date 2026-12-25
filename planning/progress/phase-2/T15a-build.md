# T15 · the proof, first half: what it found is mended

- `76c80344`: `makeRules` leaves a trigger with this version's text, makes another or missing one anew, drops an unknown one; one helper with the indexes.
- Opening an install's or an organization's database again changes no schema and commits nothing (measured with a throwaway test): nothing else to mend.
- `Main.Tally` is gone; tests use `support.Tally` (testdata/upgrade/support).
- Gates (`p2t15a-gate2.out`, load 42 to 64): only the test check fails, 6 files for the test author. No test is slow alone. T2-same 0.
