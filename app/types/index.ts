// Re-exports the tygo-generated API types. Re-export a `List*Response` only
// when a hook types its return on it.
export * from "./generated/cbzpages";
export * from "./generated/covers";
export * from "./generated/models";
export {
  type AuthorInput,
  type CombineFilesPayload,
  type DeleteBookResponse,
  type DeleteBooksPayload,
  type DeleteBooksResponse,
  type DeleteFileResponse,
  type IdentifierPayload,
  type ListBooksQuery,
  type ListBooksResponse,
  type MergeBooksPayload,
  type MergeBooksResponse,
  type MoveFilesPayload,
  type MoveFilesResponse,
  type RemovedEntities,
  type ReorderTracksPayload,
  type ResyncBookResponse,
  type ResyncFileResponse,
  type ResyncMode,
  ResyncModeRefresh,
  ResyncModeReset,
  ResyncModeScan,
  type ResyncPayload,
  type SeriesInput,
  type SidecarImpactKind,
  type SidecarImpactResponse,
  type UpdateBookPayload,
  type UpdateFileCoverFromURLPayload,
  type UpdateFileCoverPagePayload,
  type UpdateFilePayload,
} from "./generated/books";
export * from "./generated/filesystem";
export * from "./generated/jobs";
export * from "./generated/joblogs";
export * from "./generated/logs";
export * from "./generated/libraries";
export * from "./generated/auth";
export * from "./generated/users";
export * from "./generated/roles";
export * from "./generated/reading";
export * from "./generated/historyimport";
export * from "./generated/uploads";
export * from "./generated/bookmarks";
export * from "./generated/annotations";
export * from "./generated/search";
export * from "./generated/bookpreviews";
export {
  type SeriesResponse,
  type ListSeriesResponse,
  type ListSeriesBooksResponse,
  type ListSeriesBooksQuery,
  type ListSeriesQuery,
  type UpdateSeriesPayload,
  type MergeSeriesPayload,
} from "./generated/series";
export {
  type PersonResponse,
  type PersonListItem,
  type ListPeopleResponse,
  type ListNarratedFilesResponse,
  type ListPeopleQuery,
  type UpdatePersonPayload,
  type MergePeoplePayload,
} from "./generated/people";
export {
  type GenreResponse,
  type GenreListItem,
  type ListGenresResponse,
  type ListGenresQuery,
  type UpdateGenrePayload,
  type MergeGenresPayload,
} from "./generated/genres";
export {
  type TagResponse,
  type TagListItem,
  type ListTagsResponse,
  type ListTagsQuery,
  type UpdateTagPayload,
  type MergeTagsPayload,
} from "./generated/tags";
export {
  type PublisherResponse,
  type PublisherListItem,
  type ListPublishersResponse,
  type ListPublisherFilesResponse,
  type AncestorResponse,
  type ChildResponse,
  type ListPublishersQuery,
  type UpdatePublisherPayload,
  type MergePublishersPayload,
} from "./generated/publishers";
export * from "./generated/chapters";
export * from "./generated/delivery";
export * from "./generated/reach";
export {
  type Response as AudnexusChaptersResponse,
  type Chapter as AudnexusChapter,
} from "./generated/audnexus";
export {
  type ParsedAuthor,
  type ParsedChapter,
  type ParsedIdentifier,
  type ParsedMetadata,
} from "./generated/mediafile";
// Plugin API surface (ADR 0004 amendment). Aliased where the Go name differs
// from the established frontend name: the wire response for an available
// plugin is AvailablePluginResponse (the bare AvailablePlugin in generated
// plugins.ts is the repository-index entry, which the frontend never
// consumes), versions arrive annotated with compatibility, search results are
// EnrichSearchResult, and Capabilities is too generic a name to export bare.
// The Set*/Add* payload names gain a Plugin qualifier because the bare Go
// names (scoped by package plugins) are too generic for the global barrel.
export {
  type AddRepositoryPayload as AddPluginRepositoryPayload,
  type AnnotatedPluginVersion as PluginVersion,
  type AvailablePluginResponse as AvailablePlugin,
  type Capabilities as PluginCapabilities,
  type ConfigField,
  type ConfigFieldType,
  ConfigSecretMask,
  type ConfigSchema,
  type DeletableOriginalsResponse,
  type EnrichSearchResult as PluginSearchResult,
  type InstallPluginPayload,
  type LibraryPluginOrderPlugin,
  type LibraryPluginOrderResponse,
  type ListSkippedFilesQuery,
  type ListSkippedFilesResponse,
  type PluginApplyPayload,
  type PluginApplyResponse,
  type PluginConfigResponse,
  type PluginResponse,
  type PluginSearchError,
  type PluginSearchPayload,
  type PluginSearchProvider,
  type PluginSearchResponse,
  type ScanLocalPluginsResponse,
  type ScanSkippedPlugin,
  type SetFieldSettingsPayload as SetPluginFieldSettingsPayload,
  type SetLibraryOrderPayload as SetLibraryPluginOrderPayload,
  type SetOrderPayload as SetPluginOrderPayload,
  type SkippedFile,
  type SourceIntent,
  SourceIntentPlugin,
  type SourceIntents,
  SourceIntentUser,
  SourcesKeyFileName,
  type SyncRepositoryResponse,
  type UpdatePluginPayload,
} from "./generated/plugins";
export {
  type UserSettingsResponse,
  type UserSettingsPayload,
  type LibrarySettingsResponse,
  type UpdateLibrarySettingsPayload,
  type ReviewCriteriaResponse,
  type PutReviewCriteriaPayload,
} from "./generated/settings";
export * from "./generated/sharelinks";
export * from "./generated/invitelinks";
export {
  type CreateListPayload,
  type UpdateListPayload,
  type AddBooksPayload,
  type RemoveBooksPayload,
  type ReorderBooksPayload,
  type CreateSharePayload,
  type UpdateSharePayload,
  type UpdateBookListsPayload,
  type ListListsQuery,
  type ListBooksQuery as ListBooksInListQuery,
  type ListResponse,
  type ListResponsePermission,
  type ListListsResponse,
  type ListListBooksResponse,
  type CheckVisibilityResponse,
  type CopyToToReadResponse,
  type ListTemplate,
} from "./generated/lists";

// The generic `{ items, total }` prop type for list components such as
// ResourceList, which render whichever generated `List*Response` their
// caller's hook returns. ESLint keeps it out of query hooks.
export interface ResourceListResponse<T> {
  items: T[];
  total: number;
}
