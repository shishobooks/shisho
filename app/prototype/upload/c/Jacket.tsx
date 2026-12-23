import { cn } from "@/libraries/utils";

import type { UBook } from "../store";

// A small, typeset stand-in for the covers in this fake upload.
export const Jacket = ({
  book,
  className,
}: {
  book: UBook;
  className: string;
}) => (
  <div
    aria-hidden="true"
    className={cn(
      "@container flex aspect-[2/3] shrink-0 rounded-sm p-0.5 text-white shadow-sm",
      className,
    )}
    style={{
      background: `linear-gradient(100deg, oklch(0.36 0.09 ${book.hue}), oklch(0.55 0.12 ${book.hue}) 14%, oklch(0.32 0.09 ${book.hue + 30}))`,
    }}
  >
    <div className="flex w-full flex-col items-center justify-center gap-[10cqw] border border-white/30 px-[3cqw] text-center font-serif text-[12cqw] leading-tight font-semibold wrap-normal">
      <span className="line-clamp-4 text-balance">{book.title}</span>
      <span className="size-[9cqw] rotate-45 border border-white/60" />
    </div>
  </div>
);
