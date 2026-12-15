# Imported Reading Sessions may know only their day

Audible's data export logs every stretch of listening: the book, the day, the time spent, and the position at its start and end. Each stretch runs from play to pause, which is also how Shisho's web player divides **Reading Sessions**. It never says what time of day a stretch happened. Until now every Reading Session had a start and an end, and Shisho showed them. A **History Import** from Audible brings in one Reading Session per stretch, and each one is marked as knowing only its day. Shisho never shows a time of day for it.

## Considered options

- **Import only Read-throughs, with no sessions.** Rejected because the time listened, day by day, is what this export has that the other services' exports don't. It fills in years of the calendar and of the time on Reading Stats.
- **One session per book per day.** Rejected because it loses how many times the user listened that day, and because Shisho's web player would have recorded each stretch on its own.
- **Make up times and mark them as estimated.** Rejected because an estimated session is one whose length is a guess, and these lengths are exact. A made-up time on the calendar would look like a record.
- **Merge stretches that were probably one sitting.** Rejected because the export can't say how long the user paused between two stretches.

## Consequences

- **The day is the record.** It's the export's day, which is local to where the user was, and it doesn't move when they change their time zone. A stretch that ran past midnight counts on the day it began.
- **Sessions of one book on one day are ordered by position**, the only order the export gives.
- **Every place that shows when a session happened has to allow for there being no time.** Session lists show the day alone, and the calendar lists these sessions but leaves them off the day's strip of hours.
- **These sessions count as measured**, because their lengths are exact. They count toward time, and toward listening pace when they're on a **File**, as pace needs the File's length.
- **Stretches under 10 seconds are dropped.** In the export this was designed from, they were about one in seven stretches and almost none of the time.
- **Installed versions of the Shisho app keep working** (ADR 0020). They need a start and an end, so the server still sends both, with the day's sessions placed one after another from noon, or from earlier when they wouldn't fit before midnight, plus a new field that says the times aren't real. They're worked out in the user's current time zone, so they always fall on the session's day. An app from before the field shows those times, with the right day, length, and progress, and names the source by its raw value. Leaving the sessions out for those apps was rejected because the day's total wouldn't match its list, or the web.
- **A later source that knows only days can use the same mark.**
