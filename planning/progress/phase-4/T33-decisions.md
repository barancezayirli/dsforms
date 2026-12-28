# T33 · the review's findings, and what was decided (lead, 2026-12-28)

| Id | Finding | Decision |
|---|---|---|
| A1 | a company that a colleague links while we look for one is written over | fixed: the person is read again right before each write, and only what is still empty then is written |
| A2 | the same when values are tried one by one after a refusal | fixed, by the same one way of writing |
| A3 | the search for an address by pattern was not tried | settled: tried on both versions on 2026-12-28, also with "_" and among the deleted (T33-source.md); it is recorded in twentytest |
| A4 | `Judge` lets a number through that is written in other signs (full-width digits, digits in circles, other dots); the call itself refuses it | fixed: the host is judged as net/http will read it, and the test skips nothing |
| A5 | a company name that matches thousands makes the run fail each time | fixed: a company that can't be settled costs only the company. The person and the note are saved, and the run says so |
| A6 | two messages at once that name the same new company make two | stated on `Save`: one run at a time for each connection (E17). T36 holds it, and tests it |
| A7 | an error can name our own network (a resolver, a source address) | fixed: words of our own, as webhook has them; one place for both |
| A8 | a lying answer costs much memory | fixed: records are read one after the other and no more than were asked for |
| A9 | a key with a line break at its end is told as "did not answer" | fixed: blanks and line breaks around a key are cut off in `New`; one inside is a wrong key |
| A10 | `Save` has no limit in time | fixed: two minutes in all, then "did not answer", and the next try goes on where it stopped |
| - | `Judge` tells which names exist inside our network | changed (a default of the design, E14): on hosted a name without a dot, and one that ends in `.internal`, `.local`, `.localhost`, `.lan`, `.home.arpa`, `.intranet` or `.corp`, is refused by the same sentence before it is looked up. An install saves them |
