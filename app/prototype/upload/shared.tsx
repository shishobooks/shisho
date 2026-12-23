// PROTOTYPE, throwaway. Small pieces the three layouts share, so they differ
// in structure and not in wording. None of this is production code.
import {
  ArrowDown,
  ArrowUp,
  Check,
  FilePlus2,
  FolderInput,
  GripVertical,
  MoreVertical,
  Scissors,
  Trash2,
  Upload,
} from "lucide-react";
import { useState, type ReactNode } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { SortableList } from "@/components/ui/SortableList";
import { cn } from "@/libraries/utils";
import { formatCount } from "@/utils/format";

import {
  actions,
  isAudio,
  LIBRARIES,
  useUpload,
  type Candidate,
  type MetaChoice,
  type Outcome,
  type QueueItem,
  type UBook,
  type UFile,
  type UTrack,
} from "./store";

export const size = (mb: number) =>
  mb >= 1000
    ? `${(mb / 1024).toFixed(1)} GB`
    : `${mb.toFixed(mb < 10 ? 1 : 0)} MB`;

export const Cover = ({
  book,
  className,
  square,
}: {
  book: UBook;
  className?: string;
  square?: boolean;
}) => (
  <div
    aria-hidden="true"
    className={cn(
      "flex shrink-0 items-end overflow-hidden rounded-sm p-1 text-[7px] font-semibold leading-tight text-white",
      square ? "aspect-square" : "aspect-[2/3]",
      className,
    )}
    style={{
      background: `linear-gradient(160deg, oklch(0.55 0.13 ${book.hue}), oklch(0.32 0.09 ${book.hue + 30}))`,
    }}
  >
    <span className="line-clamp-3">{book.title}</span>
  </div>
);

export const TypeBadge = ({ type }: { type: string }) => (
  <Badge className="shrink-0 font-mono text-[10px]" variant="outline">
    {type}
  </Badge>
);

export const DropZone = ({ children }: { children?: ReactNode }) => {
  const [over, setOver] = useState(false);
  return (
    <div
      className={cn(
        "flex flex-col items-center rounded-lg border-2 border-dashed px-6 py-16 text-center",
        over ? "border-primary bg-primary/5" : "border-border",
      )}
      onDragLeave={() => setOver(false)}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDrop={(e) => {
        e.preventDefault();
        actions.start();
      }}
    >
      <Upload className="size-8 text-muted-foreground" />
      <h2 className="mt-4 text-lg font-semibold">Drop books or folders here</h2>
      <p className="mt-1 max-w-md text-sm text-muted-foreground">
        Ebooks, comics, and audiobooks, one at a time or a whole folder at once.
        Nothing joins your library until you've looked it over.
      </p>
      <div className="mt-5 flex gap-2">
        <Button onClick={actions.start}>Choose files</Button>
        <Button onClick={actions.start} variant="outline">
          Choose a folder
        </Button>
      </div>
      {children}
    </div>
  );
};

export const MetaToggle = ({
  value,
  onChange,
  label,
  small,
}: {
  value: MetaChoice | null;
  onChange: (v: MetaChoice) => void;
  label: string;
  small?: boolean;
}) => (
  <div
    aria-label={label}
    className="inline-flex shrink-0 rounded-md border p-0.5"
    role="group"
  >
    {(
      [
        ["identify", small ? "Identify" : "Identify myself"],
        ["auto", small ? "Automatic" : "Fill in automatically"],
      ] as const
    ).map(([key, text]) => (
      <Button
        aria-pressed={value === key}
        className={cn(
          "h-7 px-2.5 text-xs",
          value === key
            ? "bg-secondary text-foreground"
            : "text-muted-foreground",
        )}
        key={key}
        onClick={() => onChange(key)}
        size="sm"
        variant="ghost"
      >
        {text}
      </Button>
    ))}
  </div>
);

export const DestSelect = ({
  library,
  path,
  onChange,
  label,
  className,
}: {
  library: string;
  path: string;
  onChange: (library: string, path: string) => void;
  label: string;
  className?: string;
}) => (
  <Select
    onValueChange={(v) => {
      const [l, p] = v.split("|");
      onChange(l, p);
    }}
    value={library ? `${library}|${path}` : ""}
  >
    <SelectTrigger
      aria-label={label}
      className={cn("h-8 w-auto gap-2 text-xs", className)}
    >
      <SelectValue placeholder="Several" />
    </SelectTrigger>
    <SelectContent>
      {LIBRARIES.flatMap((l) =>
        l.paths.map((p) => (
          <SelectItem key={p} value={`${l.name}|${p}`}>
            {l.name}
            {l.paths.length > 1 && (
              <span className="ml-1.5 font-mono text-muted-foreground">
                {p}
              </span>
            )}
          </SelectItem>
        )),
      )}
    </SelectContent>
  </Select>
);

export const FileMenu = ({ book, file }: { book: UBook; file: UFile }) => {
  const { books } = useUpload();
  const others = books.filter((b) => b.id !== book.id && b.status === "review");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          aria-label={`More for ${file.name}`}
          size="icon-sm"
          variant="ghost"
        >
          <MoreVertical />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-80 overflow-y-auto">
        {file.tracks && (
          <DropdownMenuItem onClick={() => actions.splitTracks(file.id)}>
            <Scissors className="size-4" /> Split into one file per Track
          </DropdownMenuItem>
        )}
        {book.files.length > 1 && (
          <DropdownMenuItem onClick={() => actions.moveFile(file.id, "new")}>
            <FilePlus2 className="size-4" /> Make it a separate book
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onClick={() => actions.removeFile(file.id)}>
          <Trash2 className="size-4" /> Remove from this upload
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuLabel className="text-xs text-muted-foreground">
          Move to
        </DropdownMenuLabel>
        {others.map((b) => (
          <DropdownMenuItem
            key={b.id}
            onClick={() =>
              actions.moveFile(file.id, { in: "upload", bookId: b.id })
            }
          >
            <FolderInput className="size-4" /> {b.title}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
};

/** The Tracks a File will play, in an order the user can change. */
export const TrackList = ({
  tracks,
  onReorder,
}: {
  tracks: UTrack[];
  onReorder: (next: UTrack[]) => void;
}) => {
  const move = (from: number, by: number) => {
    const next = [...tracks];
    const [t] = next.splice(from, 1);
    next.splice(from + by, 0, t);
    onReorder(next);
  };
  return (
    <div className="max-h-72 overflow-y-auto rounded-md border p-2 [&>div]:space-y-0">
      <SortableList
        getItemId={(t) => t.id}
        items={tracks}
        onReorder={onReorder}
        renderItem={(t, i, drag) => (
          <div
            className={cn(
              "flex items-center gap-2 rounded px-1 text-xs",
              !t.existing && tracks.some((x) => x.existing) && "bg-primary/10",
            )}
          >
            <Button
              aria-label={`Drag ${t.name}`}
              className="cursor-grab"
              size="icon-sm"
              variant="ghost"
              {...drag.attributes}
              {...drag.listeners}
            >
              <GripVertical />
            </Button>
            <span className="w-7 text-right tabular-nums text-muted-foreground">
              {i + 1}
            </span>
            <span className="min-w-0 flex-1 truncate font-mono">{t.name}</span>
            {!t.existing && tracks.some((x) => x.existing) && (
              <Badge className="text-[10px]" variant="secondary">
                New
              </Badge>
            )}
            <span className="tabular-nums text-muted-foreground">
              {t.minutes}m
            </span>
            <Button
              aria-label={`Move ${t.name} up`}
              disabled={i === 0}
              onClick={() => move(i, -1)}
              size="icon-sm"
              variant="ghost"
            >
              <ArrowUp />
            </Button>
            <Button
              aria-label={`Move ${t.name} down`}
              disabled={i === tracks.length - 1}
              onClick={() => move(i, 1)}
              size="icon-sm"
              variant="ghost"
            >
              <ArrowDown />
            </Button>
          </div>
        )}
      />
    </div>
  );
};

/** Joining an existing audiobook puts its Tracks and the new ones together. */
export const setJoin = (book: UBook, join: boolean) => {
  const audio = book.files.find((f) => f.tracks);
  const joinable = book.existing?.joinable;
  if (!audio?.tracks || !joinable) return;
  const fresh = audio.tracks.filter((t) => !t.existing);
  actions.file(audio.id, {
    // CD3 sorts between CD2 and CD4.
    tracks: join
      ? [...joinable.tracks, ...fresh].sort((a, b) =>
          a.name.localeCompare(b.name),
        )
      : fresh,
  });
  actions.book(book.id, { joinTracks: join });
};

export const OUTCOMES: Record<Outcome, { text: string; tone: string }> = {
  waiting: {
    text: "Waiting for you",
    tone: "text-amber-600 dark:text-amber-400",
  },
  identified: {
    text: "Identified",
    tone: "text-green-700 dark:text-green-400",
  },
  auto: {
    text: "Filled in automatically",
    tone: "text-green-700 dark:text-green-400",
  },
  nomatch: {
    text: "No match found",
    tone: "text-amber-600 dark:text-amber-400",
  },
  skipped: { text: "Kept the file's metadata", tone: "text-muted-foreground" },
  joined: {
    text: "Added as Tracks",
    tone: "text-green-700 dark:text-green-400",
  },
  edited: {
    text: "Edited by hand",
    tone: "text-green-700 dark:text-green-400",
  },
};

/** Current values against a match, with a checkbox for each field. */
export const CompareFields = ({
  item,
  match,
}: {
  item: QueueItem;
  match: Candidate;
}) => {
  const { book, file, bookSet } = item;
  const [name, setName] = useState("");
  const bookFields: [string, string, string | undefined][] = [
    ["Title", book.title, match.title],
    ["Subtitle", bookSet ? "A Norton Critical Edition" : "", match.subtitle],
    ["Authors", book.author, match.authors],
    ["Series", bookSet ? (match.series ?? "") : "", match.series],
    ["Description", "", "A 240-word description"],
  ];
  const fileFields: [string, string, string | undefined][] = [
    ["Narrators", file.narrator ?? "", match.narrator],
    ["Publisher", "", match.publisher],
    ["Release date", "", match.date],
    [
      "Identifiers",
      "",
      isAudio(file) ? "ASIN B0C4F7K2XQ" : "ISBN 9780393969047",
    ],
  ];
  const row = (
    [label, now, next]: [string, string, string | undefined],
    on: boolean,
  ) => {
    if (!next) return null;
    const same = now === next;
    return (
      <Label
        className="grid cursor-pointer grid-cols-[auto_6rem_1fr] items-start gap-x-3 border-b py-2 text-sm last:border-b-0"
        key={label}
        variant="unstyled"
      >
        <Checkbox
          aria-label={`Use the new ${label}`}
          className="mt-0.5"
          defaultChecked={on && !same}
          disabled={same}
        />
        <span className="text-muted-foreground">{label}</span>
        <span className="min-w-0">
          <span className={cn("block", same && "text-muted-foreground")}>
            {next}
          </span>
          {!same && now && (
            <span className="block text-xs text-muted-foreground line-through">
              {now}
            </span>
          )}
          {same && (
            <span className="block text-xs text-muted-foreground">
              Already set
            </span>
          )}
        </span>
      </Label>
    );
  };
  return (
    <div className="space-y-5" key={`${file.id}-${match.plugin}-${match.date}`}>
      <section>
        <h4 className="text-xs font-medium text-muted-foreground">
          This {file.type}
        </h4>
        {fileFields.map((f) => row(f, true))}
        <div className="mt-3 space-y-1">
          <Label className="text-xs" htmlFor={`name-${file.id}`}>
            Name (optional)
          </Label>
          <Input
            className="h-8"
            id={`name-${file.id}`}
            onChange={(e) => setName(e.target.value)}
            placeholder="Illustrated Edition"
            value={name}
          />
        </div>
      </section>
      <section>
        <h4 className="text-xs font-medium text-muted-foreground">
          The book, for all its files
        </h4>
        {bookSet && (
          <p className="mt-1 text-xs text-muted-foreground">
            Already set, so nothing here changes unless you check it.
          </p>
        )}
        {bookFields.map((f) => row(f, !bookSet))}
      </section>
    </div>
  );
};

/** Stands in for the edit forms Shisho already has. */
export const EditByHand = ({
  item,
  onDone,
  children,
}: {
  item: QueueItem;
  onDone: () => void;
  children: ReactNode;
}) => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)} size="sm" variant="outline">
        {children}
      </Button>
      <Dialog onOpenChange={setOpen} open={open}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>Edit {item.book.title}</DialogTitle>
            <DialogDescription>
              Stands in for the Book and File edit forms Shisho already has.
            </DialogDescription>
          </DialogHeader>
          <DialogBody className="space-y-3">
            {[
              ["Title", item.book.title],
              ["Authors", item.book.author],
              ["Name", ""],
            ].map(([label, value]) => (
              <div className="space-y-1" key={label}>
                <Label htmlFor={`edit-${label}`}>{label}</Label>
                <Input defaultValue={value} id={`edit-${label}`} />
              </div>
            ))}
          </DialogBody>
          <DialogFooter>
            <Button onClick={() => setOpen(false)} size="sm" variant="outline">
              Cancel
            </Button>
            <Button
              onClick={() => {
                actions.resolve(item.file.id, "edited");
                setOpen(false);
                onDone();
              }}
              size="sm"
            >
              Save
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
};

export const ConfidenceBadge = ({ value }: { value: number }) => (
  <Badge
    className={cn(
      "shrink-0 self-start text-xs",
      value >= 0.9
        ? "bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400"
        : value >= 0.7
          ? "bg-yellow-100 text-yellow-800 dark:bg-yellow-900/30 dark:text-yellow-400"
          : "bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-400",
    )}
    variant="secondary"
  >
    {Math.round(value * 100)}%
  </Badge>
);

export const AddedCheck = () => (
  <Check className="size-4 text-green-700 dark:text-green-400" />
);

export const trackSummary = (f: UFile) => {
  if (!f.tracks) return null;
  const minutes = f.tracks.reduce((n, t) => n + t.minutes, 0);
  return `${formatCount(f.tracks.length, "Track")}, ${Math.floor(minutes / 60)}h ${minutes % 60}m`;
};
