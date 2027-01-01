import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { API } from "@/libraries/api";
import { setAuth } from "@/testing/auth";
import {
  AnnotationColorPink,
  AnnotationKindBookmark,
  AnnotationKindHighlight,
  PlacementExact,
  type AnnotationResponse,
  type FileAnnotationsResponse,
} from "@/types";

import AnnotationsSheet from "./AnnotationsSheet";

vi.mock("@/hooks/useAuth", () => import("@/testing/auth"));

const highlight: AnnotationResponse = {
  created_at: "2027-01-01T00:00:00Z",
  updated_at: "2027-01-01T00:00:00Z",
  id: 1,
  file_id: 41,
  kind: AnnotationKindHighlight,
  color: AnnotationColorPink,
  note: "Opening line",
  page: null,
  seconds: null,
  text: "It was a bright cold day in April, and the clocks were striking.",
  chapter: "Chapter 1",
  fraction: null,
  cfi: "epubcfi(/6/2!/4/2/1:0)",
  placement: PlacementExact,
} as AnnotationResponse;

beforeEach(() => {
  setAuth({ permissions: ["books:read"] });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("AnnotationsSheet", () => {
  // The button is named for where it goes, so a screen reader moving
  // through the list hears each one briefly; the rest describes it.
  it("names each Go to button briefly and describes it with the rest", async () => {
    vi.spyOn(API, "request").mockResolvedValue({
      highlights: true,
      annotations: [
        highlight,
        {
          ...highlight,
          id: 2,
          kind: AnnotationKindBookmark,
          color: null,
          note: null,
          chapter: null,
          text: "The gulls were quiet",
        },
      ],
    } satisfies FileAnnotationsResponse);
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AnnotationsSheet
          fileId={41}
          onJump={vi.fn()}
          onOpenChange={vi.fn()}
          open
        />
      </QueryClientProvider>,
    );

    const go = await screen.findByRole("button", {
      name: 'Go to highlight "It was a bright cold day…"',
    });
    expect(go).toHaveAccessibleDescription(
      "Chapter 1It was a bright cold day in April, and the clocks were striking.Opening line",
    );
    // A Bookmark's text trails off in its name as it does in the list.
    expect(
      screen.getByRole("button", {
        name: 'Go to bookmark "The gulls were quiet…"',
      }),
    ).toHaveAccessibleDescription("The gulls were quiet…");
  });
});
