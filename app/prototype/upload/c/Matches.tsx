import { Check, ChevronDown, Paperclip, Search } from "lucide-react";
import { useState } from "react";

import { Badge, BadgeRemoveButton } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { cn } from "@/libraries/utils";
import { formatIdentifierType, formatList } from "@/utils/format";

import { ConfidenceBadge, EditByHand, TypeBadge } from "../shared";
import {
  actions,
  candidates,
  fileIdentifiers,
  isAudio,
  type Candidate,
  type QueueItem,
} from "../store";
import { Jacket } from "./Jacket";

type Field = [string, string, string?];

const Changes = ({ item, match }: { item: QueueItem; match: Candidate }) => {
  const { book, file, bookSet } = item;
  const bookFields: Field[] = [
    ["Title", book.title, match.title],
    ["Subtitle", bookSet ? "A Norton Critical Edition" : "", match.subtitle],
    ["Authors", book.author, match.authors],
    ["Series", bookSet ? (match.series ?? "") : "", match.series],
    ["Description", "", "A 240-word description"],
  ];
  const fileFields: Field[] = [
    ["Narrators", file.narrator ?? "", match.narrator],
    ["Publisher", "", match.publisher],
    ["Release date", "", match.date],
    [
      "Identifiers",
      "",
      isAudio(file) ? "ASIN B0C4F7K2XQ" : "Google zyTCAlFPjgYC",
    ],
  ];
  const unchanged = [...fileFields, ...bookFields]
    .filter(([, now, next]) => next && now === next)
    .map(([label]) => label.toLowerCase());
  const rows = (fields: Field[], checked: boolean) =>
    fields.map(
      ([label, now, next]) =>
        next &&
        now !== next && (
          <Label
            className="grid cursor-pointer grid-cols-[auto_5.5rem_minmax(0,1fr)] items-start gap-2 py-1.5 text-sm"
            key={label}
            variant="unstyled"
          >
            <Checkbox
              aria-label={`Use the new ${label}`}
              className="mt-0.5"
              defaultChecked={checked}
            />
            <span className="text-muted-foreground">{label}</span>
            <span>
              {next}
              {now && (
                <span className="block text-xs text-muted-foreground line-through">
                  {now}
                </span>
              )}
            </span>
          </Label>
        ),
    );
  return (
    <div className="space-y-4">
      <div>
        <h4 className="mb-1 font-semibold">This {file.type}</h4>
        {rows(fileFields, true)}
        <div className="mt-1 grid grid-cols-[7rem_minmax(0,1fr)] items-center gap-2">
          <Label
            className="shrink-0 text-xs text-muted-foreground"
            htmlFor={file.id}
          >
            Name (optional)
          </Label>
          <Input
            className="h-8 min-w-0 bg-background"
            id={file.id}
            placeholder="Illustrated edition"
          />
        </div>
      </div>
      <div className="border-t pt-3">
        <h4 className="mb-1 font-semibold">All files in this book</h4>
        {bookSet && (
          <p className="mb-1 text-xs text-muted-foreground">
            Select a field to change the book’s existing metadata.
          </p>
        )}
        {rows(bookFields, !bookSet)}
        {unchanged.length > 0 && (
          <p className="mt-2 text-xs text-muted-foreground">
            No change to {formatList(unchanged)}.
          </p>
        )}
      </div>
    </div>
  );
};

const identifierText = (id: { type: string; value: string }) =>
  `${formatIdentifierType(id.type)}: ${id.value}`;

// The three things Identify searches by, laid out as in its dialog.
const SearchForm = ({
  item,
  onClose,
  onSearch,
}: {
  item: QueueItem;
  onClose: () => void;
  onSearch: () => void;
}) => {
  const { book, file } = item;
  const [query, setQuery] = useState(file.searchTitle ?? book.title);
  const [author, setAuthor] = useState(
    file.searchAuthor ?? (book.author === "Unknown author" ? "" : book.author),
  );
  const [identifiers, setIdentifiers] = useState(fileIdentifiers(file));
  return (
    <form
      className="space-y-3 border-t bg-muted/40 p-3 md:p-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (!query.trim()) return;
        actions.file(file.id, {
          searchTitle: query.trim(),
          searchAuthor: author.trim() || undefined,
          identifiers,
          noMatch: false,
          matchIndex: 0,
        });
        onSearch();
      }}
    >
      <div className="grid gap-3 @min-[40rem]:grid-cols-[3fr_2fr]">
        <div className="space-y-1">
          <Label
            className="text-xs text-muted-foreground"
            htmlFor={`query-${file.id}`}
          >
            Title, author or ISBN
          </Label>
          <Input
            autoFocus
            className="h-8 bg-background"
            id={`query-${file.id}`}
            onChange={(e) => setQuery(e.target.value)}
            value={query}
          />
        </div>
        <div className="space-y-1">
          <Label
            className="text-xs text-muted-foreground"
            htmlFor={`author-${file.id}`}
          >
            Author (optional)
          </Label>
          <Input
            className="h-8 bg-background"
            id={`author-${file.id}`}
            onChange={(e) => setAuthor(e.target.value)}
            value={author}
          />
        </div>
      </div>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="space-y-1">
          {identifiers.length > 0 && (
            <>
              <p className="text-xs text-muted-foreground">Identifiers</p>
              <div className="flex min-h-8 flex-wrap items-center gap-1.5">
                {identifiers.map((id) => (
                  <Badge
                    className="max-w-full gap-1 pr-1"
                    key={id.type + id.value}
                    variant="secondary"
                  >
                    <span className="truncate">{identifierText(id)}</span>
                    <BadgeRemoveButton
                      aria-label={`Remove identifier ${identifierText(id)}`}
                      onClick={() =>
                        setIdentifiers(identifiers.filter((x) => x !== id))
                      }
                    />
                  </Badge>
                ))}
              </div>
            </>
          )}
        </div>
        <div className="ml-auto flex gap-2">
          <Button onClick={onClose} size="sm" variant="ghost">
            Cancel
          </Button>
          <Button disabled={!query.trim()} size="sm" type="submit">
            <Search />
            Search
          </Button>
        </div>
      </div>
    </form>
  );
};

const MatchRow = ({ item }: { item: QueueItem }) => {
  const [open, setOpen] = useState(false);
  // Kept mounted once opened, so choices survive closing the row and
  // "Accept all" takes them.
  const [seen, setSeen] = useState(false);
  const [search, setSearch] = useState(false);
  const { book, file } = item;
  const found = candidates(book, file);
  const pick = file.matchIndex ?? 0;
  const match = found[pick];
  const accept = () => actions.resolve(file.id, "identified");
  const skip = (
    <Button
      onClick={() => actions.resolve(file.id, "skipped")}
      size="sm"
      variant="ghost"
    >
      Skip
    </Button>
  );
  const edit = (
    <EditByHand item={item} onDone={() => undefined}>
      Edit by hand
    </EditByHand>
  );
  const change = (
    <Button
      aria-expanded={search}
      onClick={() => setSearch(!search)}
      size="sm"
      variant="outline"
    >
      <Search />
      Change search
    </Button>
  );
  const supplements = book.files.filter((f) => f.supplement);
  return (
    <li className="scroll-mt-44 text-sm wrap-anywhere" id={file.id + "-match"}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 p-3 md:px-4">
        <Jacket book={book} className="w-8" />
        <div className="min-w-0 flex-1">
          <h3 className="flex flex-wrap items-center gap-x-2 gap-y-1 font-semibold">
            {book.title}
            <TypeBadge type={file.type} />
          </h3>
          {match ? (
            <p className="mt-0.5 text-xs text-muted-foreground">
              {match.title !== book.title && (
                <span className="font-medium text-foreground">
                  {match.title} ·{" "}
                </span>
              )}
              {match.publisher}, {match.date} · {match.plugin}
            </p>
          ) : (
            <p className="mt-0.5 text-xs text-amber-700 dark:text-amber-400">
              No match found
            </p>
          )}
          {supplements.map((f) => (
            <p
              className="mt-1 flex items-center gap-1 text-xs text-muted-foreground"
              key={f.id}
            >
              <Paperclip className="size-3" />
              {f.name}
            </p>
          ))}
        </div>
        {match && (
          <span className="flex items-center">
            <ConfidenceBadge value={match.confidence} />
          </span>
        )}
        <div className="flex basis-full flex-wrap items-center justify-end gap-2 @min-[40rem]:basis-auto">
          {match ? (
            <>
              <Button
                aria-expanded={open}
                onClick={() => {
                  setOpen(!open);
                  setSeen(true);
                  setSearch(false);
                }}
                size="sm"
                variant="ghost"
              >
                {open ? "Close" : "Check it"}{" "}
                <ChevronDown className={cn(open && "rotate-180")} />
              </Button>
              {!open && (
                <Button onClick={accept} size="sm" variant="outline">
                  Accept
                </Button>
              )}
            </>
          ) : (
            <>
              {change}
              {edit}
              {skip}
            </>
          )}
        </div>
      </div>
      {search && (
        <SearchForm
          item={item}
          onClose={() => setSearch(false)}
          onSearch={() => {
            setOpen(true);
            setSeen(true);
            setSearch(false);
          }}
        />
      )}
      {seen && match && (
        <div
          className={cn("border-t bg-muted/40 p-3 md:p-4", !open && "hidden")}
        >
          <div className="grid gap-5 @min-[42rem]:grid-cols-[minmax(16rem,2fr)_minmax(0,3fr)] @min-[42rem]:gap-6">
            <div>
              <div className="mb-2 flex items-center justify-between gap-2">
                <h4 className="font-semibold">Matches</h4>
                {!search && (
                  <Button
                    aria-expanded={search}
                    className="text-xs"
                    onClick={() => setSearch(!search)}
                    variant="link"
                  >
                    Change search
                  </Button>
                )}
              </div>
              {!search && (
                <p className="mb-2 text-xs text-muted-foreground">
                  Searched for{" "}
                  {[
                    file.searchTitle ?? book.title,
                    file.searchAuthor ?? book.author,
                    ...fileIdentifiers(file).map(identifierText),
                  ].join(", ")}
                </p>
              )}
              <div aria-label="Matches" className="space-y-2" role="group">
                {found.map((c, i) => (
                  <Button
                    aria-pressed={pick === i}
                    className={cn(
                      "block w-full rounded-md border bg-background p-3 text-left hover:border-primary/50",
                      pick === i && "border-primary bg-primary/5",
                    )}
                    key={c.plugin + c.date}
                    onClick={() => actions.file(file.id, { matchIndex: i })}
                    variant="unstyled"
                  >
                    <span className="flex justify-between gap-2 font-medium">
                      {c.title}
                      <ConfidenceBadge value={c.confidence} />
                    </span>
                    <span className="mt-1 block text-xs text-muted-foreground">
                      {c.publisher}, {c.date}
                    </span>
                    <span className="mt-0.5 block text-xs text-muted-foreground">
                      {c.plugin}
                    </span>
                  </Button>
                ))}
              </div>
            </div>
            <Changes
              item={item}
              key={pick + (file.searchTitle ?? "")}
              match={match}
            />
          </div>
          <div className="mt-4 flex flex-wrap items-center gap-2 border-t pt-3">
            {edit}
            {skip}
            <Button className="ml-auto" onClick={accept} size="sm">
              Accept
            </Button>
          </div>
        </div>
      )}
    </li>
  );
};

export const Matches = ({ waiting }: { waiting: QueueItem[] }) => {
  const found = waiting.filter((i) => !i.file.noMatch);
  // The ones worth a look come first, and stay put while they are changed.
  const sorted = [...waiting].sort(
    (a, b) => (a.file.weak ?? 1) - (b.file.weak ?? 1),
  );
  return (
    <section className="@container scroll-mt-44 space-y-3" id="upload-matches">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold">
            {found.length ? "Check the matches" : "Unmatched files"}
          </h2>
          <p className="mt-1 text-sm text-muted-foreground">
            {found.length
              ? "The least certain are first. Change any you like, then accept the rest."
              : "Try another search, edit by hand or keep the file’s metadata."}
          </p>
        </div>
        {found.length > 0 && (
          <Button
            onClick={() =>
              found.forEach(({ file }) =>
                actions.resolve(file.id, "identified"),
              )
            }
            size="sm"
          >
            <Check />
            Accept all {found.length}
          </Button>
        )}
      </div>
      <ul className="divide-y rounded-md border bg-card">
        {sorted.map((item) => (
          <MatchRow item={item} key={item.file.id} />
        ))}
      </ul>
    </section>
  );
};
