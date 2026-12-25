// Files the user chose or dropped, with the folder each was chosen in, for
// an Upload. A dropped folder is walked through, every level of it.
import type { CreateUploadFile, UploadResponse } from "@/types";

export interface ChosenFile {
  file: File;
  // The folder path the file was chosen in, "" for a file on its own.
  folder: string;
}

const folderOf = (relativePath: string) => {
  const parts = relativePath.split("/").filter(Boolean);
  return parts.slice(0, -1).join("/");
};

/** The files of a file input, folders included for a folder chosen. */
export const filesFromInput = (list: FileList | null): ChosenFile[] =>
  Array.from(list ?? []).map((file) => ({
    file,
    folder: folderOf(file.webkitRelativePath ?? ""),
  }));

const readEntries = (reader: FileSystemDirectoryReader) =>
  new Promise<FileSystemEntry[]>((resolve, reject) =>
    reader.readEntries(resolve, reject),
  );

const fileOf = (entry: FileSystemFileEntry) =>
  new Promise<File>((resolve, reject) => entry.file(resolve, reject));

const walk = async (
  entry: FileSystemEntry,
  folder: string,
  out: ChosenFile[],
) => {
  if (entry.isFile) {
    out.push({ file: await fileOf(entry as FileSystemFileEntry), folder });
    return;
  }
  if (!entry.isDirectory) return;
  const path = folder ? `${folder}/${entry.name}` : entry.name;
  const reader = (entry as FileSystemDirectoryEntry).createReader();
  // A folder's entries come in batches until an empty one.
  for (;;) {
    const batch = await readEntries(reader);
    if (batch.length === 0) return;
    for (const child of batch) await walk(child, path, out);
  }
};

/** Whether a drag carries files from outside the page. */
export const draggingFiles = (e: DragEvent | React.DragEvent) =>
  Array.from(e.dataTransfer?.types ?? []).includes("Files");

/** The files dropped, every file in a dropped folder included. */
export const filesFromDrop = async (
  data: DataTransfer | null,
): Promise<ChosenFile[]> => {
  if (!data) return [];
  // Entries must be taken before the first await: the browser empties the
  // drop's items once the event's handler returns.
  const entries = Array.from(data.items ?? [])
    .filter((item) => item.kind === "file")
    .map((item) => item.webkitGetAsEntry?.() ?? null);
  if (entries.length === 0 || entries.some((e) => e === null)) {
    return Array.from(data.files).map((file) => ({ file, folder: "" }));
  }
  const out: ChosenFile[] = [];
  for (const entry of entries) await walk(entry as FileSystemEntry, "", out);
  return out;
};

/** What the server is told of each chosen file. */
export const describeFiles = (chosen: ChosenFile[]): CreateUploadFile[] =>
  chosen.map(({ file, folder }) => ({
    name: file.name,
    folder: folder || undefined,
    size: file.size,
    modified_at: file.lastModified
      ? new Date(file.lastModified).toISOString()
      : undefined,
  }));

// Whether a chosen file was last changed when the Upload's copy was, to the
// second, when both are known. A file changed since is another file, whose
// bytes can't continue the ones sent.
const sameChange = (modifiedAt: string | null, file: File) =>
  !modifiedAt ||
  !file.lastModified ||
  Math.floor(Date.parse(modifiedAt) / 1000) ===
    Math.floor(file.lastModified / 1000);

// A folder path as Shisho stores it (cleanFolder in pkg/uploads): forward
// slashes, each part trimmed, empty, "." and ".." parts dropped.
const storedFolder = (folder: string) =>
  folder
    .replace(/\\/g, "/")
    .split("/")
    .map((part) => part.trim())
    .filter((part) => part !== "" && part !== "." && part !== "..")
    .join("/");

/**
 * Pairs chosen files with the Upload's files still to arrive that this tab
 * doesn't hold: by name, folder, size, and modification time, or without
 * the folder for a file chosen again on its own after a reload. Each Upload
 * file pairs with one chosen file at most.
 */
export const pairWithUpload = (
  upload: UploadResponse,
  chosen: ChosenFile[],
  held: (uploadFileId: number) => boolean,
) => {
  const open = upload.files.filter(
    (f) => f.status === "waiting" && !held(f.id),
  );
  const paired: { file: File; uploadFileId: number }[] = [];
  const unpaired: ChosenFile[] = [];
  const taken = new Set<number>();
  const find = (c: ChosenFile, withFolder: boolean) =>
    open.find(
      (f) =>
        !taken.has(f.id) &&
        f.name === c.file.name &&
        f.size === c.file.size &&
        sameChange(f.modified_at, c.file) &&
        (!withFolder || f.folder === storedFolder(c.folder)),
    );
  for (const c of chosen) {
    const match =
      find(c, true) ?? (storedFolder(c.folder) === "" ? find(c, false) : null);
    if (match) {
      taken.add(match.id);
      paired.push({ file: c.file, uploadFileId: match.id });
    } else {
      unpaired.push(c);
    }
  }
  return { paired, unpaired };
};
