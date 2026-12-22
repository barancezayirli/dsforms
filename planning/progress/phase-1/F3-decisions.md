# F3 decisions (lead)

- A writer waits up to 30 seconds for its turn.
- A message that arrives during a restore is in the restored data, or its sender is told that it was not stored. It is never answered as stored and then missing. This was so before F3 and is fixed in it.
- A post waits for one turn, not two: what a filter rule counts is written together with the message. When the rule is gone by then, the message is stored all the same.
- When an agent's token was last used is recorded without holding up the answer, with at most one such write waiting for each token. A withdrawn token is refused at once, as today.
- Opening an unread message marks it as read first, as today.
- A restore waits 5 seconds for its turn to swap the data, as today, and then gives up with its reason and changes nothing, so that visitors don't wait behind it for longer.
