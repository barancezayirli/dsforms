# When a test fails and the cause isn't obvious

Read by the builders and `escalation` only when a test fails for a reason they don't already know.

1. **No fix before the cause.** Read the whole error. Reproduce it with the narrowest command. Say in one sentence
   what is wrong and why, with the evidence.
2. **Look at the boundaries.** When the failure crosses components, check what goes in and comes out at each
   boundary (log or assert it) until you find the one where it goes wrong.
3. **One change at a time.** Make the smallest change that tests your explanation. If it doesn't fix it, undo it
   before trying the next one. Don't stack guesses.
4. **Compare with what works.** Find a similar case in the codebase that passes, and list every difference.
5. **After three failed fixes, stop.** Three explanations that didn't hold usually mean the design is wrong, not the
   code. Don't try a fourth. Undo the attempts, and report:
   - what fails, with the error;
   - the three explanations you tried and what each showed;
   - what you think is wrong in the design.

   The lead records it as a question for the owner and goes on with the tasks that don't depend on it.

Never re-run until green, add a sleep, raise a timeout, skip the test or weaken the assertion.
