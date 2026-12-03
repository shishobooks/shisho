package com.shishobooks.shisho.core

/**
 * The account database's migrations, in order. The first, "v1", is the whole
 * schema the first release ships: until that release it's edited in place,
 * and debug builds rebuild a database whose migrations changed. Once it has
 * shipped it's never edited again; every change after is a new migration
 * appended after it.
 */
internal val catalogMigrations = listOf(Migration("v1") { db -> createCatalog(db); createReadingRecord(db) })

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
            first_copy_finished INTEGER NOT NULL DEFAULT 0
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
            created_at REAL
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
 * The user's reading record as the feed sends it: each Book's record, its
 * Read-throughs, their place in each File, and Lists.
 */
private fun createReadingRecord(db: Db) {
    db.run(
        """
        CREATE TABLE user_books (
            book_id INTEGER PRIMARY KEY,
            rating INTEGER,
            to_read_position INTEGER,
            reference INTEGER NOT NULL,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run(
        """
        CREATE TABLE read_throughs (
            id INTEGER PRIMARY KEY,
            book_id INTEGER,
            end_day TEXT,
            outcome TEXT NOT NULL,
            paused INTEGER NOT NULL,
            -- When the Read-through was last read, as the server's Last read
            -- sort counts it, for the same sort here.
            last_read_at REAL,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run("CREATE INDEX read_throughs_by_book ON read_throughs (book_id)")
    db.run("CREATE TABLE reading_positions (file_id INTEGER PRIMARY KEY, percentage REAL NOT NULL, generation INTEGER NOT NULL)")
    db.run(
        """
        CREATE TABLE lists (
            id INTEGER PRIMARY KEY,
            name TEXT NOT NULL,
            description TEXT,
            is_ordered INTEGER NOT NULL,
            default_sort TEXT NOT NULL,
            owner_name TEXT NOT NULL,
            permission TEXT NOT NULL,
            -- JSON: [{"user_id","username","permission"}], for its owner and
            -- managers.
            shares TEXT NOT NULL,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run(
        """
        CREATE TABLE list_books (
            list_id INTEGER NOT NULL REFERENCES lists (id) ON DELETE CASCADE,
            position INTEGER NOT NULL,
            book_id INTEGER NOT NULL,
            sort_order INTEGER,
            added_at REAL NOT NULL,
            PRIMARY KEY (list_id, position)
        )
        """,
    )
    db.run("CREATE INDEX list_books_by_book ON list_books (book_id)")
}
