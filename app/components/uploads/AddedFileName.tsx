import { Loader2 } from "lucide-react";

import type { UploadFileResponse } from "@/types";
import { fileTypeLabel } from "@/utils/format";

// What a converted file was made from, and what becomes of the original.
const convertedText = (file: UploadFileResponse) => {
  const from =
    file.converted_from && file.converted_from !== file.file_type
      ? `${file.name}, a ${fileTypeLabel(file.converted_from)} file`
      : file.name;
  return `Converted from ${from}. ${
    file.keeps_original
      ? "The original is kept as a supplement."
      : "The original is deleted once it's added."
  }`;
};

/**
 * A file's name in a Book's files as it'll be added: what it was converted
 * to, or `name` when its folder tells it apart, then that it's converting,
 * or what it was and what becomes of the original.
 */
export const AddedFileName = ({
  file,
  name,
}: {
  file: UploadFileResponse;
  name?: string;
}) => (
  <>
    <span className="font-medium">
      {name ?? file.converted_name ?? file.name}
    </span>
    {file.status === "converting" ? (
      <span className="flex items-center gap-1.5 text-muted-foreground">
        <Loader2 aria-hidden="true" className="size-3 animate-spin" />
        Converting…
      </span>
    ) : (
      file.converted_from && (
        <span className="block text-muted-foreground">
          {convertedText(file)}
        </span>
      )
    )}
  </>
);
