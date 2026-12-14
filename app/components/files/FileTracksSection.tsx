import TruncatedText from "@/components/library/TruncatedText";
import type { File } from "@/types";
import { sortedTracks } from "@/utils/audioTracks";
import { isAudiobookFileType } from "@/utils/fileTypes";
import { formatCount, formatPlayerTime } from "@/utils/format";

/**
 * The Tracks an audiobook File plays in order, read-only: each one's place,
 * path within the Book folder (with its title tag beneath, when it has one),
 * and length. A File of one Track has nothing to list that the On disk
 * section doesn't.
 */
const FileTracksSection = ({ file }: { file: File }) => {
  const tracks = sortedTracks(file.tracks);
  if (!isAudiobookFileType(file.file_type) || tracks.length < 2) return null;

  return (
    <section aria-labelledby="file-tracks-heading">
      <h2
        className="mb-3 text-sm text-muted-foreground"
        id="file-tracks-heading"
      >
        {formatCount(tracks.length, "Track")}
      </h2>
      <ol>
        {tracks.map((track, index) => (
          <li
            className="flex items-center gap-3 border-b border-border py-2 last:border-b-0"
            key={track.id}
          >
            <span className="w-8 shrink-0 text-right text-sm tabular-nums text-muted-foreground">
              {(index + 1).toLocaleString()}
            </span>
            <div className="min-w-0 flex-1">
              <TruncatedText className="truncate text-sm">
                {track.relative_path}
              </TruncatedText>
              {track.title && (
                <TruncatedText className="truncate text-xs text-muted-foreground">
                  {track.title}
                </TruncatedText>
              )}
            </div>
            <span className="shrink-0 font-mono text-sm text-muted-foreground">
              {formatPlayerTime(track.duration_seconds)}
            </span>
          </li>
        ))}
      </ol>
    </section>
  );
};

export default FileTracksSection;
