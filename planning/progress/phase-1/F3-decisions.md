# F3 decisions (lead)

- A writer waits up to 30 seconds for its turn.
- A message that arrives during a restore is in the restored data, or its sender is told that it was not stored. It is never answered as stored and then missing. This was so before F3 and is fixed in it.
- A post waits for one turn, not two: what a filter rule counts is written together with the message. When the rule is gone by then, the message is stored all the same.
- When an agent's token was last used is recorded without holding up the answer, with at most one such write waiting for each token; one that is waiting when the program stops may be lost. A withdrawn token is refused at once, as today.
- Opening an unread message marks it as read first, as today.
- A restore waits 5 seconds for its turn to swap the data, as today, and then gives up with its reason and changes nothing, so that visitors don't wait behind it for longer.
- "During a restore" begins when the restore takes its turn. What came in before that, also while the uploaded file was being checked, is replaced like all other data; the question before a restore says so (its words come with the Backups page in T13).
- A restore never goes ahead over a write that isn't finished: it waits its 5 seconds for it, then gives up.
- There is no restore by command, so nothing is tested for one.
- Writers wait in a queue inside the program, in the order they came. The 30 seconds count once, for the queue and the database together.
- A restore keeps its turn until it is finished or undone, so nobody can write in between. This holds for the server and for commands. Nobody but the restore writes to the data until it is finished.
- The turn a restore keeps is SQLite's own: it takes the turn to write on the uploaded file before anything moves, and keeps it until it is finished or undone. There is no lock on the data folder, so a restore works on every disk where the app itself works.
- After a restore that could not be undone, whoever writes is told that the service has to be restarted, not to try again.
- While a restore is undone, the restored file goes before its `-shm`, which holds the turn. At no step is a write of another process answered as stored and then gone.
- A `-shm` whose data file is not there holds no message and nobody's turn. It never causes a warning, and the next restore clears it. Only when it can't be removed is that restore refused, before anything moves, and the message names it and says to remove it: going on would end with the service down. A `-wal` or `-journal` set aside still stops the next restore, also when it is alone: it may hold messages.
- A rush on a slow disk stays as it is. The disk's own speed is the limit, and each message is safe on it before the visitor is told "ok": `synchronous=FULL` stays, since `NORMAL` would be many times faster and could lose answered messages in a power cut. Whoever is refused hears it after 30 seconds, and nothing refused is stored.

Messages stored on Linux, two runs each, both versions in the same container on a disk that does 50 safe writes a second (measured at 025b568):

| Sent at once | 1.3.0 | This build |
|---|---|---|
| 50 | 50, 50 | 50, 50 |
| 200 | 66, 51 | 200, 200 |
| 500 | 63, 95 | 432, 448 |
