# The server records what each Shisho app event made, and the app names those records by the event

The Shisho app makes Read-throughs offline, and the server answers each journal event only with whether it took it in (ADR 0024). So when the user deleted a Read-through the phone made, the phone waited for the feed to bring the server's copy and guessed which one it was by its Book and days. When another device had started the same Book that day, the server's Start made nothing, and the guess deleted the other device's Read-through and its Reading Sessions. Now the server records, for each event it takes in, what it did: the Read-through it made, if any, and whether it reset the Book's Reading Positions. A delete of a Read-through the phone made names the event that made it, and the server deletes whatever that event made, or nothing when it made none. The answer to an event says whether it reset the Reading Positions, so the phone puts back the places it reset when the server didn't. A resent event answered as a duplicate carries the same outcome, so a lost answer loses nothing.

## Considered options

- **Answer each making event with the id of the Read-through it made**, and keep the delete waiting on the phone until the answer names it. Rejected because the delete still waits, and the Book's later changes have to wait behind it in the journal, which reorders them against other Books' changes. Naming the event lets the delete go at once, in the journal's order.

## Consequences

- **It's a capability (ADR 0020).** For a server without it, the app keeps guessing which Read-through a delete means, as before, and holds every later event behind a delete still waiting, so nothing is reordered.
- **An event the server took in before it kept outcomes counts as having made nothing**, so a delete naming it deletes nothing rather than the wrong Read-through. The app names by event only an event sent while the server listed the capability, or not sent yet; for others it guesses as before. At worst a deleted Read-through comes back with the next sync, and the user deletes it again.
