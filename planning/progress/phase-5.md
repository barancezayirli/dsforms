# Phase 5: the record

- 2026-12-29 12:01 the owner approves the plan with its drawings
- 2026-12-29 17:02 the owner has it start beside the last run of phase 4; T47, T48 and T49 claimed, their tests are being written side by side
- 2026-12-29 17:31 T48 built d0a64cca: the rules for setting up a form stand in internal/setup and the pages ask it. Two things a page refuses now that it took before: on the hosted service an address inside our network, for the page after a message and for a freebie's link; and `https://` without a server for a new form's chat
- 2026-12-29 17:52 T48's review: every page keeps its rules; one finding for the tools that come: two known steps could lead a visitor to somebody else's page on a server that many share. Only exactly the page that is on is known now (design E8 changed by the lead)
- 2026-12-29 17:54 T48 done, merged aabb80d5
- 2026-12-29 17:35 T49 built c08c52b4, T47 at 17:59 0fb34f36, both to their strict reviews
- 2026-12-29 18:02 T49 done, merged: no important finding. TAG-AC16: e2e/json.spec.ts (another origin, a real browser), asked_first_test.go, sent_as_json_test.go
- 2026-12-29 18:47 the owner: every value of a field that is sent several times is kept (T57), and every test counts for coverage wherever it stands (T58); phase 4 merged
- 2026-12-29 19:23 T50 done, merged. TAG-AC17: person_address_test.go, e2e/fields.spec.ts; pictures in planning/qa/phase-5/t50/. A hint at an Email field after the first is new and was not drawn
- 2026-12-29 19:30 T47 done, merged. TAG-AC3, TAG-AC5: internal/tags/tags_test.go, internal/store/tags_*_test.go, internal/steps/tags_test.go. "Run it for every message" for a step that has a tag is left to T52
- 2026-12-29 19:43 T58 done, merged: every test counts for coverage, minimums unchanged; 57 ordinary and 34 long parts. The job "cover" itself is seen green in the long run at the end of the phase
- 2026-12-29 20:08 T57 done, merged. TAG-AC19: every_value_test.go. An address keeps its first value; a block rule sees each value
- 2026-12-29 20:50 T53 done, merged. TAG-AC6: agent_rights_test.go; TAG-AC7: internal/mcpserver/tag_tools_test.go, tag_lists_test.go; pictures in planning/qa/phase-5/t53/
- 2026-12-29 20:56 T51 done, merged. TAG-AC1: message_tags_test.go; TAG-AC2: inbox_tags_test.go, e2e/tags.spec.ts, e2e/list-behind.spec.ts; pictures in planning/qa/phase-5/t51/
- 2026-12-29 21:40 T52 done, merged. TAG-AC4: steps_for_tag_test.go, internal/store/tags_play_test.go; TAG-AC9: steps_waiting_test.go, hosted_steps_waiting_test.go, freebie_waiting_test.go; pictures in planning/qa/phase-5/t52/
- 2026-12-29 21:55 small batch 3 merged: a yes counts only for what the question named (e2e/asked.spec.ts); an empty list asks for no tags
- 2026-12-30 01:40 T54 done, merged. TAG-AC8, TAG-AC11: agent_setup_test.go; TAG-AC10: agent_setup_play_test.go, internal/setup/address_test.go
- 2026-12-30 02:50 T55 done, merged. TAG-AC12: skills_page_test.go, skills_words_test.go, e2e/skills.spec.ts; pictures in planning/qa/phase-5/t55/. Step 2 of the page differs from the drawing ("or add the file as a skill"), as a loose file is no skill in Claude Code
