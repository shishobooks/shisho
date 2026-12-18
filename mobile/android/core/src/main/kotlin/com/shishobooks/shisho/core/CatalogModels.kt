package com.shishobooks.shisho.core

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** A Book as the Library grid shows it. */
data class BookSummary(
    val id: Long,
    val libraryId: Long,
    val title: String,
    val authors: String,
    val coverVersion: String,
    val coverAspectRatio: String,
    /** The File Types of its main Files, in their order, each once. */
    val fileTypes: List<String>,
    /**
     * The user's Reading Status by the server's name, their Rating in quarter
     * stars, and how far through a Read-through underway is, from 0 to 1, for
     * the cover's bookmark, Rating badge, and progress bar.
     */
    val status: String? = null,
    val rating: Int? = null,
    val progress: Double? = null,
)

/** A Book as its detail screen shows it. */
data class BookDetail(
    val summary: BookSummary,
    val subtitle: String?,
    val description: String?,
    val authors: List<Author>,
    val series: List<Series>,
    val files: List<File>,
    val genres: List<Named>,
    val tags: List<Named>,
    /** The year its newest File with a release date was released. */
    val publishedYear: String?,
    /** Its Library's tag namespaces, which group its tags. */
    val tagNamespaces: List<String>,
) {
    data class Author(val personId: Long, val name: String, val role: String?)

    data class Series(val seriesId: Long, val name: String, val number: Double?, val numberEnd: Double?)

    /** A Genre or Tag the Book names. */
    data class Named(val id: Long, val name: String)

    /** A File's identifier, such as its ISBN. */
    @Serializable
    data class Identifier(val type: String, val value: String)

    data class Narrator(val personId: Long, val name: String)

    data class File(
        val id: Long,
        val fileType: String,
        val fileRole: String,
        val sizeBytes: Long,
        /**
         * The File's label among its Book's Files: its name, or its filename.
         * Empty from a server that doesn't send one.
         */
        val displayName: String,
        /** Keys the File's own cover; empty when it has none. */
        val coverVersion: String,
        /** The File's narrators, in order. */
        val narrators: List<Narrator>,
        val durationSeconds: Double?,
        val publisherId: Long?,
        val publisher: String?,
        val identifiers: List<Identifier>,
        val pageCount: Long?,
        val wordCount: Long?,
        /** RFC 3339, as the server sends it. */
        val releaseDate: String?,
        val codec: String?,
        val bitrate: Long?,
        val language: String?,
        val abridged: Boolean?,
        val url: String?,
        val readingDirection: String?,
        val filepath: String,
        val modifiedAt: Double?,
        val addedAt: Double?,
        /** How far through the File the user is, from 0 to 1. */
        val progress: Double?,
        /** What the File requires an app to understand (ADR 0037). */
        val requires: List<String> = emptyList(),
        /** Its Tracks in play order, when a server speaking app protocol 2 sent them (ADR 0037). */
        val tracks: List<AudioTrack> = emptyList(),
    ) {
        /**
         * This version can open it: it knows the File Type (ADR 0021) and
         * everything the File requires (ADR 0037). One it can't is still
         * listed on its Book's page, saying it's not supported, and can't be
         * downloaded ([openableFile]).
         */
        val isSupported: Boolean get() = FileTypes.isKnown(fileType) && FileRequirements.supported(requires)
    }
}

data class LibrarySummary(val id: Long, val name: String)

/** Where the sync is in the change feed (ADR 0023). */
data class SyncState(
    val cursor: Long,
    /** Increases each time the catalog is downloaded again from the start. */
    val generation: Long,
    /**
     * The catalog is being downloaded again: rows from an older generation
     * are kept on screen until it finishes, then dropped.
     */
    val startingOver: Boolean,
    /** When the feed last answered, in milliseconds since 1970. */
    val lastSyncedAt: Long?,
    /**
     * How far the server's deletions had expired at the last page, which the
     * next request sends back with the cursor.
     */
    val expiredThrough: Long,
)

/** Which kind of resource a browsing screen lists. */
enum class ResourceKind(internal val table: String, internal val idColumn: String) {
    Series("series", "series_id"),
    Person("persons", "person_id"),
    Genre("genres", "genre_id"),
    Tag("tags", "tag_id"),
    Publisher("publishers", "publisher_id"),
    ;

    /** The kind's search index, made as the server's. */
    internal val index: String get() = "${table}_fts"
}

/** A Series, Person, Genre, Tag, or Publisher as a browsing list shows it. */
data class ResourceSummary(
    val id: Long,
    val name: String,
    /** A Tag's namespace in its Library ([TagNamespaces]), or null. */
    val namespace: String? = null,
    /** The name to show: a namespaced Tag's without its prefix. */
    val shownName: String = name,
    /** How many of the device's Books name it. */
    val bookCount: Int,
    /**
     * The line under the name, as the web app's lists show it: a Person's
     * sort name, and other names it's found by.
     */
    val detail: String = "",
    /**
     * A Publisher's parent, which its line names first where the screen isn't
     * the parent's own page.
     */
    val parentName: String? = null,
    /** A Person's Books they wrote, and Files they narrated. */
    val authoredCount: Int = 0,
    val narratedCount: Int = 0,
    /** Every Publisher under a Publisher, at any depth. */
    val subPublisherCount: Int = 0,
    /**
     * A Publisher's Files and its sub-publishers', which the web counts
     * rather than Books, since a publisher belongs to a File, and how many of
     * those are its sub-publishers'.
     */
    val fileCount: Int = 0,
    val subPublisherFileCount: Int = 0,
    /** Its first Books, for the covers its row shows. */
    val previews: List<BookSummary> = emptyList(),
)

/** A resource another one's page links to by name. */
data class ResourceLink(val id: Long, val name: String)

/** A Series, Person, Genre, Tag, or Publisher's own page. */
data class ResourceDetail(
    val kind: ResourceKind,
    val id: Long,
    val name: String,
    val description: String?,
    val aliases: List<String>,
    /** A Person's narrated Files, which the web counts rather than Books. */
    val narratedFiles: Int = 0,
    /** A Tag's namespace in its Library ([TagNamespaces]), or null. */
    val namespace: String? = null,
    /** The name to show: a namespaced Tag's without its prefix. */
    val shownName: String = name,
    /** A Publisher's parents, from the top of its tree down to its own. */
    val ancestors: List<ResourceLink> = emptyList(),
    /**
     * A Publisher's own children, by name, as the web's page lists them: each
     * one, even one no File names, so every sub-publisher it counts can be
     * reached.
     */
    val children: List<ResourceSummary> = emptyList(),
    /**
     * A Publisher's Files with its sub-publishers', and how many of those are
     * its sub-publishers', as the web's page badges them.
     */
    val fileCount: Int = 0,
    val subPublisherFileCount: Int = 0,
)

/**
 * A File in a resource's list of Files, as the web's lists them: a
 * Publisher's page lists its Files rather than Books.
 */
data class ResourceFile(
    val id: Long,
    /** The Book it's in, for its cover and the line under its name. */
    val book: BookSummary,
    val fileType: String,
    val displayName: String,
    val coverVersion: String,
    val durationSeconds: Double?,
    val pageCount: Long?,
    val wordCount: Long?,
)

/** A List as the Lists tab shows it. */
data class ListSummary(
    val id: Long,
    val name: String,
    /** The id a List made on this device was made under, which its page follows. */
    val localId: String? = null,
    val description: String?,
    /** "owner", or what the List Share allows. */
    val permission: String,
    val ownerName: String,
    val bookCount: Int,
    /** Who it's shared with, for its owner and managers. */
    val shares: List<ListShare> = emptyList(),
)

/** Someone a List is shared with. */
@Serializable
data class ListShare(@SerialName("user_id") val userId: Long, val username: String, val permission: String)

/** The user's own standing with a Book: their Reading Status and Rating. */
data class BookStanding(
    /** The server's name for the Reading Status, or null for none. */
    val status: String?,
    /** Quarter stars, 1 to 20, or null when unrated. */
    val rating: Int?,
)

/** What a search found on the device. */
data class SearchResults(
    val books: List<BookSummary> = emptyList(),
    val series: List<ResourceSummary> = emptyList(),
    val persons: List<ResourceSummary> = emptyList(),
    val genres: List<ResourceSummary> = emptyList(),
    val tags: List<ResourceSummary> = emptyList(),
    val publishers: List<ResourceSummary> = emptyList(),
) {
    val isEmpty: Boolean get() = books.isEmpty() && series.isEmpty() && persons.isEmpty() && genres.isEmpty() && tags.isEmpty() && publishers.isEmpty()
}

/** One of a File's chapters, as its page lists them. */
data class FileChapter(
    val id: Long,
    val title: String,
    /** How far under a top-level chapter it sits, for an EPUB's contents. */
    val depth: Int,
    val startSeconds: Double?,
    /** 0-based, as the server keeps it. */
    val startPage: Long?,
)

/**
 * The Books near a Book, as the web Book page's Related panel groups them:
 * the rest of each of its Series, its first author's Books, and the Lists
 * it's on, led by To Read when it's queued.
 */
data class BookRelated(
    val series: List<Group> = emptyList(),
    /** Only when the author has another Book. */
    val author: Group? = null,
    val lists: List<Group> = emptyList(),
) {
    /** What a group is, and where its heading goes. */
    sealed interface Source {
        data class Series(val id: Long, val name: String) : Source
        data class Person(val id: Long, val name: String) : Source
        data class List(val id: Long, val name: String, val localId: String? = null) : Source
        data object ToRead : Source
    }

    /** What a Book's line says beside its title. */
    sealed interface Meta {
        /** A Series Number; a comic's says whether it's a volume or chapter. */
        data class Number(val range: String, val unit: String?, val comic: Boolean) : Meta
        data class Year(val year: String) : Meta
        data class Place(val place: Long) : Meta
    }

    data class Line(val book: BookSummary, val meta: Meta?)

    data class Group(
        val source: Source,
        /** Every Book in it, which can be more than it lists. */
        val total: Int,
        val lines: kotlin.collections.List<Line>,
    )

    val isEmpty: Boolean get() = series.isEmpty() && author == null && lists.isEmpty()

    companion object {
        /** The most Books a group lists, as on the web; its page has the rest. */
        const val MAX_BOOKS = 100
    }
}

/**
 * What the Library grid is narrowed to, as the web gallery's filters do.
 * Genres and Tags go by name, so a filter carries across Libraries.
 */
@Serializable
data class LibraryFilter(
    /**
     * Reading Statuses by the server's names, with "none" for a Book without
     * one.
     */
    val statuses: Set<String> = emptySet(),
    /**
     * The Rating range, in quarter stars, as the web's slider sets it; either
     * end null leaves it open. With neither, unrated Books count too.
     */
    val minRating: Int? = null,
    val maxRating: Int? = null,
    val fileTypes: Set<String> = emptySet(),
    val genres: Set<String> = emptySet(),
    val tags: Set<String> = emptySet(),
    /** A BCP 47 tag, as the Files have it, or null for every language. */
    val language: String? = null,
    /** Only Books with a File downloaded to this device. The app's own: the web has no Downloads. */
    val downloaded: Boolean = false,
) {
    val isEmpty: Boolean get() = this == LibraryFilter()
}

/** A genre or tag the filters offer, with how many Books have it. */
data class FilterOption(
    val name: String,
    val count: Int,
    /**
     * A tag's namespaces in the Libraries that have it, null for none, as
     * each Library splits it ([TagNamespaces]): one name can be namespaced in
     * one Library and plain in another.
     */
    val namespaces: List<String?> = listOf(null),
    /** The name without its prefix, where some Library namespaces it. */
    val shownName: String? = null,
)

/** The choices the filters offer for a Library, from what its Books have. */
data class FilterOptions(
    val fileTypes: List<String> = emptyList(),
    val genres: List<FilterOption> = emptyList(),
    val tags: List<FilterOption> = emptyList(),
    val languages: List<String> = emptyList(),
    /** The tag namespaces the tag picker can narrow to. */
    val tagNamespaces: List<String> = emptyList(),
)

/** What has a cover of its own. */
sealed interface CoverOwner {
    val id: Long

    data class Book(override val id: Long) : CoverOwner
    data class File(override val id: Long) : CoverOwner
}

data class CoverKey(val owner: CoverOwner, val version: String)
