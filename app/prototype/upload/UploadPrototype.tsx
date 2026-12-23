// PROTOTYPE, throwaway. Do not merge to master.
//
// Question: how should adding books from the browser work and look, from
// dropping files to the last one identified (ADR 0040)?
// Three layouts, switched with ?variant=, at
// /libraries/:libraryId/prototype-upload. The bar at the bottom jumps between
// moments of the flow.
import { ChevronLeft, ChevronRight, Upload } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";
import { toast } from "sonner";

import LibraryLayout from "@/components/library/LibraryLayout";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { cn } from "@/libraries/utils";
import { formatCount } from "@/utils/format";

import { size } from "./shared";
import { actions, isOpen, totals, useUpload, type Scene } from "./store";
import { VariantA } from "./VariantA";
import { VariantB } from "./VariantB";
import { VariantC } from "./VariantC";

const VARIANTS = [
  { key: "A", name: "Guided steps", Component: VariantA },
  { key: "B", name: "Workbench", Component: VariantB },
  { key: "C", name: "Questions first", Component: VariantC },
];
const SCENES: [Scene, string][] = [
  ["start", "Choose files"],
  ["review", "Uploading"],
  ["metadata", "Just added"],
  ["done", "Finished"],
];

const Switcher = ({ index }: { index: number }) => {
  const [params, setParams] = useSearchParams();
  const state = useUpload();
  const [showState, setShowState] = useState(false);
  const go = useCallback(
    (by: number) => {
      const next = new URLSearchParams(params);
      next.set(
        "variant",
        VARIANTS[(index + by + VARIANTS.length) % VARIANTS.length].key,
      );
      setParams(next, { replace: true });
    },
    [index, params, setParams],
  );
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (
        el.closest(
          "input, textarea, [contenteditable], [role=menu], [role=listbox], [role=dialog]",
        )
      )
        return;
      if (e.key === "ArrowLeft") go(-1);
      if (e.key === "ArrowRight") go(1);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [go]);
  const barButton =
    "rounded-full px-2.5 py-1 text-xs text-white hover:bg-white/20";
  return (
    <>
      {showState && (
        <pre className="fixed bottom-20 right-4 z-50 max-h-[60vh] w-96 overflow-auto rounded-lg bg-black p-3 text-[10px] text-green-300 shadow-xl">
          {JSON.stringify(
            state.books.map((b) => ({
              title: b.title,
              status: b.status,
              target: b.target,
              library: b.library,
              meta: b.meta,
              files: b.files.map((f) =>
                [
                  f.type,
                  `${Math.round(f.progress * 100)}%`,
                  f.excluded && "left out",
                  f.meta,
                  f.outcome,
                ]
                  .filter(Boolean)
                  .join(" "),
              ),
            })),
            null,
            1,
          )}
        </pre>
      )}
      <div className="fixed inset-x-0 bottom-0 z-50 flex h-11 items-center gap-1 overflow-x-auto bg-fuchsia-800 px-2 text-white *:shrink-0 md:justify-center">
        <Button
          aria-label="Previous layout"
          className={barButton}
          onClick={() => go(-1)}
          variant="unstyled"
        >
          <ChevronLeft className="size-4" />
        </Button>
        <span className="min-w-36 text-center text-sm font-semibold">
          {VARIANTS[index].key} ({VARIANTS[index].name})
        </span>
        <Button
          aria-label="Next layout"
          className={barButton}
          onClick={() => go(1)}
          variant="unstyled"
        >
          <ChevronRight className="size-4" />
        </Button>
        <span className="mx-1 h-5 w-px bg-white/40" />
        {SCENES.map(([key, label]) => (
          <Button
            className={cn(barButton, state.scene === key && "bg-white/25")}
            key={key}
            onClick={() => actions.scene(key)}
            variant="unstyled"
          >
            {label}
          </Button>
        ))}
        <span className="mx-1 h-5 w-px bg-white/40" />
        <Button
          className={barButton}
          onClick={actions.finishTransfers}
          variant="unstyled"
        >
          Finish uploads
        </Button>
        <Button
          className={barButton}
          onClick={() => setShowState(!showState)}
          variant="unstyled"
        >
          State
        </Button>
      </div>
    </>
  );
};

// Where the indicator goes back to, layout included.
let lastUrl = "/libraries/1/prototype-upload";

const UploadPrototype = () => {
  const { pathname, search } = useLocation();
  useEffect(() => {
    lastUrl = pathname + search;
  }, [pathname, search]);
  const [params] = useSearchParams();
  const index = Math.max(
    0,
    VARIANTS.findIndex((v) => v.key === params.get("variant")),
  );
  const { Component } = VARIANTS[index];
  return (
    <LibraryLayout>
      <div className="pb-20">
        <Component />
      </div>
      <Switcher index={index} />
    </LibraryLayout>
  );
};

/** The button the library and book pages would gain. */
export const AddBooksButton = ({ label }: { label: string }) => {
  const { libraryId } = useParams();
  const open = isOpen(useUpload());
  return (
    <Button asChild size="sm" variant="outline">
      <Link
        onClick={() => !open && actions.scene("start")}
        to={
          open ? lastUrl : `/libraries/${libraryId}/prototype-upload?variant=C`
        }
      >
        <Upload className="h-4 w-4" />
        {open ? "Continue upload" : label}
      </Link>
    </Button>
  );
};

/** Files dropped anywhere on the library page start an upload. */
export const DropAnywhere = () => {
  const { libraryId } = useParams();
  const navigate = useNavigate();
  const open = isOpen(useUpload());
  const [over, setOver] = useState(false);
  useEffect(() => {
    const isFiles = (e: DragEvent) => e.dataTransfer?.types.includes("Files");
    const onOver = (e: DragEvent) => {
      if (!isFiles(e)) return;
      e.preventDefault();
      setOver(true);
    };
    const onLeave = (e: DragEvent) => {
      if (!e.relatedTarget) setOver(false);
    };
    const onDrop = (e: DragEvent) => {
      if (!isFiles(e)) return;
      e.preventDefault();
      if (open) {
        toast.info("Finish this upload before adding more.");
        navigate(lastUrl);
        return;
      }
      actions.start();
      navigate(`/libraries/${libraryId}/prototype-upload?variant=C`);
    };
    window.addEventListener("dragover", onOver);
    window.addEventListener("dragleave", onLeave);
    window.addEventListener("drop", onDrop);
    return () => {
      window.removeEventListener("dragover", onOver);
      window.removeEventListener("dragleave", onLeave);
      window.removeEventListener("drop", onDrop);
    };
  }, [libraryId, navigate, open]);
  if (!over) return null;
  return (
    <div className="pointer-events-none fixed inset-4 z-50 flex items-center justify-center rounded-xl border-2 border-dashed border-primary bg-background/90 text-xl font-semibold">
      {open ? "Finish your current upload first" : "Drop to add books"}
    </div>
  );
};

/** Follows the user around the rest of Shisho while files are sent. */
export const UploadIndicator = () => {
  const state = useUpload();
  const { pathname } = useLocation();
  const t = totals(state);
  if (pathname.endsWith("/prototype-upload") || t.left === 0) return null;
  return (
    <div className="fixed bottom-4 right-4 z-50 w-72 rounded-md border bg-background p-4 shadow-lg">
      <div className="flex items-center gap-2 text-sm font-medium">
        <Upload className="size-4" />
        <span className="flex-1">Uploading {formatCount(t.left, "file")}</span>
        <Button asChild size="sm" variant="link">
          <Link to={lastUrl}>Open</Link>
        </Button>
      </div>
      <Progress className="my-2 h-1.5" value={t.percent} />
      <p className="text-xs text-muted-foreground">
        {size(t.mb - t.done)} left. Keep this tab open.
      </p>
    </div>
  );
};

export default UploadPrototype;
