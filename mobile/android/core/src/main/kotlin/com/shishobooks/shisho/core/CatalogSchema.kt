package com.shishobooks.shisho.core

/**
 * The account database's migrations, in order. The first, "v1", is the whole
 * schema the first release ships: until that release it's edited in place,
 * and debug builds rebuild a database whose migrations changed. Once it has
 * shipped it's never edited again; every change after is a new migration
 * appended after it.
 */
internal val catalogMigrations = listOf(
    Migration("v1") { db ->
        createCatalog(db)
        createReadingRecord(db)
        createJournal(db)
        createBookmarks(db)
        createDownloads(db)
        createReaderState(db)
        createPageLists(db)
    },
    Migration("v2") { db ->
        addTracks(db)
        addFeedProtocol(db)
    },
    // Its own migration, since closed testing's builds may already have run "v2".
    Migration("v3") { db ->
        // Queued, but paused by the user (DownloadRow.paused).
        db.run("ALTER TABLE downloads ADD COLUMN paused INTEGER NOT NULL DEFAULT 0")
        // How far it had got when paused (DownloadRow.pausedFraction).
        db.run("ALTER TABLE downloads ADD COLUMN paused_fraction REAL")
    },
    Migration("v4") { db ->
        // When the feed first brought a Read-through as finished, for
        // finishedDownloads. Unlike ended_seen_at, changing the day it was
        // finished leaves it. Those already here take that, the closest
        // known.
        db.run("ALTER TABLE synced_read_throughs ADD COLUMN finished_seen_at REAL")
        db.run("UPDATE synced_read_throughs SET finished_seen_at = ended_seen_at WHERE outcome = 'finished'")
    },
)

/**
 * The catalog as the feed sends it: where the sync is, Libraries, Books and
 * their Files, chapters, and people, Series, Persons, Genres, Tags, and
 * Publishers, what the user can access, and the search index.
 */
private fun createCatalog(db: Db) {
    db.run(
        """
        CREATE TABLE sync_state (
            id INTEGER PRIMARY KEY CHECK (id = 1),
            cursor INTEGER NOT NULL DEFAULT 0,
            generation INTEGER NOT NULL DEFAULT 0,
            starting_over INTEGER NOT NULL DEFAULT 0,
            feed_version INTEGER NOT NULL DEFAULT 0,
            last_synced_at INTEGER,
            expired_through INTEGER NOT NULL DEFAULT 0,
            -- False until a download from the start records what the user
            -- could access when it began; access changes after are answered
            -- from then.
            access_known INTEGER NOT NULL DEFAULT 0,
            -- The Library the user opens on, as each feed page says, which a
            -- new account opens on too and whose saved sort All Libraries
            -- takes.
            -- The download from the start under way is the account's first
            -- copy, and one finished that the Library tab hasn't opened for.
            first_copy INTEGER NOT NULL DEFAULT 0,
            first_copy_finished INTEGER NOT NULL DEFAULT 0,
            -- The feed was asked to leave CBZs' pages out
            -- (CatalogStore.feedPagesLeftOut).
            pages_left_out INTEGER NOT NULL DEFAULT 0
        )
        """,
    )
    db.run("INSERT INTO sync_state (id) VALUES (1)")
    // The user's default Library, or no row: apart from sync_state, which
    // every sync changes, so screens that read it don't read again for each.
    db.run("CREATE TABLE default_library (library_id INTEGER NOT NULL)")
    db.run(
        """
        CREATE TABLE libraries (
            id INTEGER PRIMARY KEY,
            name TEXT NOT NULL,
            cover_aspect_ratio TEXT NOT NULL,
            sort_spec TEXT NOT NULL,
            -- The tag name prefixes it groups tags by, as JSON.
            tag_namespaces TEXT NOT NULL,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run(
        """
        CREATE TABLE books (
            id INTEGER PRIMARY KEY,
            library_id INTEGER NOT NULL,
            title TEXT NOT NULL,
            subtitle TEXT,
            sort_title TEXT NOT NULL,
            authors TEXT NOT NULL,
            description TEXT,
            -- Where the server keeps the Book, which search finds it by.
            filepath TEXT NOT NULL,
            cover_version TEXT NOT NULL,
            created_at REAL NOT NULL,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run("CREATE INDEX books_by_library ON books (library_id)")
    db.run("CREATE INDEX books_by_date_added ON books (created_at, id)")
    db.run(
        """
        CREATE TABLE book_authors (
            book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
            position INTEGER NOT NULL,
            person_id INTEGER NOT NULL,
            name TEXT NOT NULL,
            sort_name TEXT NOT NULL,
            role TEXT,
            PRIMARY KEY (book_id, position)
        )
        """,
    )
    db.run("CREATE INDEX book_authors_by_person ON book_authors (person_id)")
    db.run(
        """
        CREATE TABLE book_series (
            book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
            position INTEGER NOT NULL,
            series_id INTEGER NOT NULL,
            name TEXT NOT NULL,
            sort_name TEXT NOT NULL,
            number REAL,
            number_end REAL,
            unit TEXT,
            PRIMARY KEY (book_id, position)
        )
        """,
    )
    db.run("CREATE INDEX book_series_by_series ON book_series (series_id)")
    db.run(
        """
        CREATE TABLE book_files (
            id INTEGER PRIMARY KEY,
            book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
            position INTEGER NOT NULL,
            file_type TEXT NOT NULL,
            file_role TEXT NOT NULL,
            size_bytes INTEGER NOT NULL,
            display_name TEXT NOT NULL,
            -- Each File's own cover, which can differ from its Book's.
            cover_version TEXT NOT NULL,
            release_date TEXT,
            page_count INTEGER,
            word_count INTEGER,
            duration_seconds REAL,
            publisher_id INTEGER,
            publisher TEXT,
            -- JSON: [{"type","value"}].
            identifiers TEXT NOT NULL,
            codec TEXT,
            bitrate INTEGER,
            language TEXT,
            abridged INTEGER,
            url TEXT,
            reading_direction TEXT,
            filepath TEXT NOT NULL,
            file_modified_at REAL,
            created_at REAL,
            -- A CBZ's pages as JSON names, in the server's order, when the
            -- feed sends them; page_lists has them otherwise.
            pages TEXT NOT NULL DEFAULT '[]'
        )
        """,
    )
    db.run("CREATE INDEX book_files_by_book ON book_files (book_id)")
    // The Publishers list counts each one's Files and walks its tree.
    db.run("CREATE INDEX book_files_by_publisher ON book_files (publisher_id)")
    db.run(
        """
        CREATE TABLE book_file_chapters (
            file_id INTEGER NOT NULL REFERENCES book_files (id) ON DELETE CASCADE,
            position INTEGER NOT NULL,
            chapter_id INTEGER NOT NULL,
            parent_id INTEGER,
            title TEXT NOT NULL,
            start_ms INTEGER,
            start_page INTEGER,
            -- Where it starts, as the book's navigation document wrote it,
            -- for the reader's table of contents.
            href TEXT,
            PRIMARY KEY (file_id, position)
        )
        """,
    )
    for ((table, column) in listOf("book_genres" to "genre_id", "book_tags" to "tag_id")) {
        db.run(
            """
            CREATE TABLE $table (
                book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
                position INTEGER NOT NULL,
                $column INTEGER NOT NULL,
                name TEXT NOT NULL,
                PRIMARY KEY (book_id, position)
            )
            """,
        )
        db.run("CREATE INDEX ${table}_by_$column ON $table ($column)")
    }
    db.run(
        """
        CREATE TABLE book_narrators (
            file_id INTEGER NOT NULL REFERENCES book_files (id) ON DELETE CASCADE,
            position INTEGER NOT NULL,
            book_id INTEGER NOT NULL,
            person_id INTEGER NOT NULL,
            name TEXT NOT NULL,
            PRIMARY KEY (file_id, position)
        )
        """,
    )
    db.run("CREATE INDEX book_narrators_by_book ON book_narrators (book_id)")
    db.run("CREATE INDEX book_narrators_by_person ON book_narrators (person_id)")
    for (kind in ResourceKind.entries) {
        db.run(
            """
            CREATE TABLE ${kind.table} (
                id INTEGER PRIMARY KEY,
                library_id INTEGER NOT NULL,
                name TEXT NOT NULL,
                sort_name TEXT NOT NULL,
                description TEXT,
                parent_id INTEGER,
                aliases TEXT NOT NULL,
                generation INTEGER NOT NULL
            )
            """,
        )
        db.run("CREATE INDEX ${kind.table}_by_library ON ${kind.table} (library_id)")
    }
    db.run("CREATE INDEX publishers_by_parent ON publishers (parent_id)")
    // What the user can access, and how far a Library or List gained since
    // has been fetched whole (ADR 0023).
    db.run("CREATE TABLE library_access (library_id INTEGER PRIMARY KEY, cursor INTEGER NOT NULL DEFAULT 0, complete INTEGER NOT NULL)")
    db.run("CREATE TABLE list_access (list_id INTEGER PRIMARY KEY, complete INTEGER NOT NULL)")
    // The search index, made as the server makes its own (the same columns in
    // the same order, unicode61, with prefix indexes), so a search finds what
    // the web finds, in the same ranking. Rows are keyed by rowid equal to the
    // record's id.
    for ((table, columns) in listOf(
        "books_fts" to "book_id UNINDEXED, library_id UNINDEXED, title, filepath, subtitle, authors, filenames, narrators, series_names",
        "series_fts" to "series_id UNINDEXED, library_id UNINDEXED, name, description, book_titles, book_authors",
        "persons_fts" to "person_id UNINDEXED, library_id UNINDEXED, name, sort_name",
        "genres_fts" to "genre_id UNINDEXED, library_id UNINDEXED, name",
        "tags_fts" to "tag_id UNINDEXED, library_id UNINDEXED, name",
        "publishers_fts" to "publisher_id UNINDEXED, library_id UNINDEXED, name",
    )) {
        db.run("CREATE VIRTUAL TABLE $table USING fts5($columns, tokenize='unicode61', prefix='2,3')")
    }
}

/**
 * The user's reading record: each Book's record, its Read-throughs, their
 * place in each File, and Lists. The feed's copy is kept in the synced_
 * tables, apart from what screens read: user_books, read_throughs, lists,
 * and list_books hold it with the changes the server hasn't confirmed laid
 * over it, rebuilt whenever either changes (rebuildLayer, ADR 0024).
 * Accepted changes wait in journal_applied until the feed brings them back,
 * so nothing flickers in between. Reading Stats and its Calendar keep a copy
 * of each range they showed, with what it was fetched after.
 */
private fun createReadingRecord(db: Db) {
    db.run(
        """
        CREATE TABLE user_books (
            book_id INTEGER PRIMARY KEY,
            rating INTEGER,
            to_read_position INTEGER,
            reference INTEGER NOT NULL,
            page_flow TEXT,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run(
        """
        CREATE TABLE read_throughs (
            id INTEGER PRIMARY KEY,
            book_id INTEGER,
            begin_day TEXT,
            end_day TEXT,
            -- The moments a change not yet confirmed began or ended it,
            -- which the server dates in the user's time zone, not the
            -- phone's, and the event that made one made here.
            began_at REAL,
            ended_at REAL,
            made_seq INTEGER,
            outcome TEXT NOT NULL,
            paused INTEGER NOT NULL,
            -- When the Read-through was last read, as the server's Last read
            -- sort counts it, for the same sort here.
            last_read_at REAL,
            -- The Book's title and authors (JSON), kept for Reading History
            -- once the Book is deleted.
            book_title TEXT,
            book_authors TEXT,
            -- A change the server hasn't confirmed made or changed it, or
            -- ended it (ReadingLayer).
            pending INTEGER NOT NULL DEFAULT 0,
            ended_here INTEGER NOT NULL DEFAULT 0,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run("CREATE INDEX read_throughs_by_book ON read_throughs (book_id)")
    // The server's place in each File, in the one form its source reads:
    // seconds in an audiobook, a CFI in an ebook, a 0-based page in a
    // Page-based File.
    db.run(
        """
        CREATE TABLE reading_positions (
            file_id INTEGER PRIMARY KEY,
            seconds REAL,
            cfi TEXT,
            page INTEGER,
            percentage REAL NOT NULL,
            occurred_at REAL NOT NULL,
            device_id TEXT,
            -- The Device's name as its user sees it, or none for the web and
            -- for a Device deleted since.
            device_name TEXT,
            source TEXT NOT NULL,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run(
        """
        CREATE TABLE lists (
            id INTEGER PRIMARY KEY,
            -- The id this installation made it under, for one made here.
            local_id TEXT,
            name TEXT NOT NULL,
            description TEXT,
            is_ordered INTEGER NOT NULL,
            default_sort TEXT NOT NULL,
            owner_id INTEGER NOT NULL,
            owner_name TEXT NOT NULL,
            permission TEXT NOT NULL,
            -- JSON: [{"user_id","username","permission"}], for its owner and
            -- managers.
            shares TEXT NOT NULL DEFAULT '[]',
            pending INTEGER NOT NULL DEFAULT 0,
            generation INTEGER NOT NULL
        )
        """,
    )
    // A List's Books are kept by Book rather than by place in the List, so a
    // Book added, removed, or moved writes only its own row and those of the
    // Books whose place changes, never every row after it. They're ordered by
    // listBookOrder; tiebreak orders those with the same sort_order and
    // added_at as the List has them.
    db.run(
        """
        CREATE TABLE list_books (
            list_id INTEGER NOT NULL REFERENCES lists (id) ON DELETE CASCADE,
            book_id INTEGER NOT NULL,
            sort_order INTEGER,
            added_at REAL NOT NULL,
            tiebreak INTEGER NOT NULL,
            PRIMARY KEY (list_id, book_id)
        )
        """,
    )
    db.run("CREATE INDEX list_books_by_book ON list_books (book_id)")
    // The feed's copy, which only the feed writes.
    db.run(
        """
        CREATE TABLE synced_user_books (
            book_id INTEGER PRIMARY KEY,
            rating INTEGER,
            to_read_position INTEGER,
            reference INTEGER NOT NULL,
            page_flow TEXT,
            generation INTEGER NOT NULL
        )
        """,
    )
    // ended_seen_at is when the feed brought a Read-through's finish or Did
    // Not Finish, the outcome and end day it has now: a copy of Reading Stats
    // fetched before then may not count it. ended_seen_seq is the feed's
    // place for it, which a copy counts when it's at or before the copy's
    // cursor, and former_book_id the Book it had before the server deleted
    // the Book, which a copy of the Calendar fetched then keys its finish by.
    db.run(
        """
        CREATE TABLE synced_read_throughs (
            id INTEGER PRIMARY KEY,
            book_id INTEGER,
            begin_day TEXT,
            end_day TEXT,
            outcome TEXT NOT NULL,
            paused INTEGER NOT NULL,
            last_read_at REAL,
            book_title TEXT,
            book_authors TEXT,
            generation INTEGER NOT NULL,
            ended_seen_at REAL,
            ended_seen_seq INTEGER,
            former_book_id INTEGER
        )
        """,
    )
    db.run("CREATE INDEX synced_read_throughs_by_book ON synced_read_throughs (book_id)")
    db.run(
        """
        CREATE TABLE synced_lists (
            id INTEGER PRIMARY KEY,
            local_id TEXT,
            name TEXT NOT NULL,
            description TEXT,
            is_ordered INTEGER NOT NULL,
            default_sort TEXT NOT NULL,
            owner_id INTEGER NOT NULL,
            owner_name TEXT NOT NULL,
            permission TEXT NOT NULL,
            shares TEXT NOT NULL DEFAULT '[]',
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run(
        """
        CREATE TABLE synced_list_books (
            list_id INTEGER NOT NULL REFERENCES synced_lists (id) ON DELETE CASCADE,
            book_id INTEGER NOT NULL,
            sort_order INTEGER,
            added_at REAL NOT NULL,
            tiebreak INTEGER NOT NULL,
            PRIMARY KEY (list_id, book_id)
        )
        """,
    )
    // Changes the server took in that the feed hasn't brought back yet,
    // as the journal held them. sent_unnamed is the journal's.
    db.run(
        """
        CREATE TABLE journal_applied (
            seq INTEGER PRIMARY KEY,
            event_id TEXT NOT NULL,
            type TEXT NOT NULL,
            at REAL NOT NULL,
            payload TEXT NOT NULL,
            file_id INTEGER,
            book_id INTEGER,
            accepted_at REAL NOT NULL,
            sent_unnamed INTEGER NOT NULL DEFAULT 0
        )
        """,
    )
    // Reading Stats as the server last sent each range: 0 for all time, or
    // the year.
    db.run("CREATE TABLE stats_cache (range_key INTEGER PRIMARY KEY, body TEXT NOT NULL, fetched_at REAL NOT NULL)")
    // Reading Sessions the server took in that no copy of Reading Stats
    // counts yet, and how much of each sitting the copies do count, so a
    // sitting's later snapshot adds only what's new. seq is the session's
    // place in the journal when it was sent: the server put it in a
    // Read-through among those its earlier events left, and a counted
    // sitting's seq is its first's, where the server put the whole sitting.
    db.run("CREATE TABLE unstated_sessions (event_id TEXT PRIMARY KEY, payload TEXT NOT NULL, accepted_at REAL NOT NULL, seq INTEGER)")
    db.run("CREATE TABLE counted_sessions (session_id TEXT PRIMARY KEY, seconds REAL NOT NULL, counted_at REAL NOT NULL, seq INTEGER)")
    // Read-through deletes waiting for the id the feed brings
    // (deleteOnceKnown). seq and event_id are the delete's in the journal,
    // which names the Read-through by its id here until then, and made_seq
    // the event's that made it: the Book's events before that are about
    // older Read-throughs, so they say nothing of it. The deleted
    // Read-through's days, and when it began and ended, and the ids of the
    // Book's Read-throughs the feed had brought then pick out the one its
    // events made; taken_in says the server took in one of them. Kept once
    // it has the id until Reading Stats count the delete, so the
    // Read-through's sessions stay out of them meanwhile. A delete by the
    // server's id has it from the start (keepDeletedReadThrough), and its
    // days and outcome are the synced copy's, so a finish the copies count
    // leaves them until they count the delete (deletedEnds), with when the
    // feed brought it, and has no Book when the server deleted the Book; a
    // delete waiting for its id has no outcome.
    //
    // made_event_id is the event that made a Read-through made here, and
    // by_event says the delete names it by that event rather than waiting
    // for its id (ADR 0033), decided when the delete is first sent.
    // ended_seen_seq and former_book_id are the synced copy's.
    db.run(
        """
        CREATE TABLE pending_read_through_deletes (
            seq INTEGER PRIMARY KEY,
            event_id TEXT NOT NULL,
            book_id INTEGER,
            begin_day TEXT,
            end_day TEXT,
            began_at REAL,
            ended_at REAL,
            made_seq INTEGER,
            known_ids TEXT NOT NULL,
            taken_in INTEGER NOT NULL,
            deleted_at REAL NOT NULL,
            read_through_id INTEGER,
            accepted_at REAL,
            outcome TEXT,
            ended_seen_at REAL,
            ended_seen_seq INTEGER,
            former_book_id INTEGER,
            made_event_id TEXT,
            by_event INTEGER NOT NULL DEFAULT 0
        )
        """,
    )
    // When each Book was last opened on this device, for Home's Recent
    // Reference. It's this device's own and never synced; clearing a Book
    // takes it off until it's opened again.
    db.run("CREATE TABLE recent_opens (book_id INTEGER PRIMARY KEY, opened_at REAL NOT NULL)")
    // The places a Start or Add to To Read reset here, by the journal
    // event's seq, each row as JSON, until the server says whether it reset
    // them too (resetPlaces).
    db.run(
        """
        CREATE TABLE reset_saves (
            seq INTEGER NOT NULL,
            place_table TEXT NOT NULL,
            file_id INTEGER NOT NULL,
            row TEXT NOT NULL,
            PRIMARY KEY (seq, place_table, file_id)
        )
        """,
    )
    // Reading Stats' Calendar as the server last sent each part of it, by
    // CalendarCacheKey, with the time zone its days are in and when the
    // Calendar last showed it. And when this device sent changes the copies
    // may not count yet (markCalendarStale).
    db.run(
        """
        CREATE TABLE calendar_cache (
            cache_key TEXT PRIMARY KEY,
            body TEXT NOT NULL,
            fetched_at REAL NOT NULL,
            time_zone TEXT NOT NULL,
            viewed_at REAL NOT NULL
        )
        """,
    )
    db.run("CREATE TABLE calendar_stale (id INTEGER PRIMARY KEY AUTOINCREMENT, marked_at REAL NOT NULL)")
}

/**
 * This installation's own place in each File, and the journal of changes
 * made on the device (ADR 0024), which can't be downloaded again.
 */
private fun createJournal(db: Db) {
    // This installation's own place in each File it played: an audiobook's
    // in seconds.
    db.run(
        """
        CREATE TABLE local_positions (
            file_id INTEGER PRIMARY KEY,
            seconds REAL NOT NULL,
            cfi TEXT,
            page INTEGER,
            percentage REAL NOT NULL,
            updated_at REAL NOT NULL,
            -- When the server's place was from when this device first moved
            -- since its last sync.
            base_occurred_at REAL,
            -- Another device's place that arrived while this one had moves of
            -- its own to send, offered until the user picks, with the name of
            -- the Device it's from.
            offer_seconds REAL,
            offer_cfi TEXT,
            offer_page INTEGER,
            offer_percentage REAL,
            offer_occurred_at REAL,
            offer_source TEXT,
            offer_device_id TEXT,
            offer_device_name TEXT
        )
        """,
    )
    // This device's place in each File to the whole percent covers and
    // lists show. The player saves its place every few seconds; a list that
    // reads local_progress instead of local_positions runs again only when
    // the percent it shows changes. Kept by syncLocalProgress rather than
    // triggers, which the Database's observation can't see. A File's row
    // goes while another device's newer place is where it opens
    // (dropOutdatedProgress), and comes back when it's read here or the
    // user stays here instead (resolveOffer).
    db.run("CREATE TABLE local_progress (file_id INTEGER PRIMARY KEY, percentage REAL NOT NULL)")
    // Changes made on the device, oldest first, until the server takes them
    // in. held_for is the capability list a server that didn't understand
    // one listed then: it waits until that changes.
    db.run(
        """
        CREATE TABLE journal (
            seq INTEGER PRIMARY KEY AUTOINCREMENT,
            event_id TEXT NOT NULL UNIQUE,
            type TEXT NOT NULL,
            at REAL NOT NULL,
            payload TEXT NOT NULL,
            file_id INTEGER,
            -- The Book an event is about, so a Book's changes are found
            -- without reading every payload.
            book_id INTEGER,
            -- Position events of one sitting replace each other until sent;
            -- the end of a File never is replaced.
            coalesce_key TEXT,
            -- The Bookmark an event is about, so deleting one not yet sent
            -- drops its other events.
            bookmark_id TEXT,
            held_for TEXT,
            held_reason TEXT,
            -- When a batch holding it was sent: from then on the server may
            -- have it, even when its answer never came.
            sent_at REAL,
            -- Whether a batch sent it to a server that didn't list
            -- journal_outcomes, which kept nothing of what it made.
            sent_unnamed INTEGER NOT NULL DEFAULT 0
        )
        """,
    )
    db.run("CREATE INDEX journal_by_book ON journal (book_id)")
    db.run("CREATE INDEX journal_by_coalesce_key ON journal (coalesce_key)")
    db.run("CREATE INDEX journal_by_bookmark ON journal (bookmark_id)")
    // The sitting being timed, at most one, as JSON.
    db.run("CREATE TABLE open_sitting (id INTEGER PRIMARY KEY CHECK (id = 1), sitting TEXT NOT NULL)")
    // Changes the server refused, for the user to read.
    db.run("CREATE TABLE journal_notes (id INTEGER PRIMARY KEY AUTOINCREMENT, at REAL NOT NULL, event_type TEXT NOT NULL, reason TEXT NOT NULL)")
}

/**
 * One row per File the user downloaded or asked to (ADR 0022). It has no
 * foreign key to book_files, whose rows a Book's update deletes and inserts
 * again; a row whose File left the catalog is found by [orphanedDownloads]
 * and removed with its file. remove_pending is unused since Remove when
 * finished goes by [finishedDownloads].
 */
private fun createDownloads(db: Db) {
    db.run(
        """
        CREATE TABLE downloads (
            file_id INTEGER PRIMARY KEY,
            file_type TEXT NOT NULL,
            -- queued, done, or failed (DownloadState).
            state TEXT NOT NULL,
            -- The File's size in the catalog while queued, and the bytes on
            -- the device once done.
            size_bytes INTEGER NOT NULL,
            -- The File's size in the catalog when it was queued. A File
            -- replaced on the server shows as a new size there, and downloads
            -- again. Kept apart from size_bytes, so a catalog size that never
            -- matched the bytes doesn't download it over and over.
            catalog_size INTEGER NOT NULL DEFAULT 0,
            error TEXT,
            -- Queued again for a replaced File, its old copy still here.
            replacing INTEGER NOT NULL DEFAULT 0,
            requested_at REAL NOT NULL,
            -- Finished while the reader still had it open, so it goes once
            -- the reader lets go of it, or at the next launch.
            remove_pending INTEGER NOT NULL DEFAULT 0
        )
        """,
    )
}
