import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import { cn } from "@/libraries/utils";

/**
 * A link that reads as text, with a faint underline that darkens on hover,
 * so a run of them (an author list, a series, a publisher) stays calm. With
 * no `to`, the text renders plain: a Share Link recipient, or a role the
 * target page would refuse.
 */
const TextLink = ({
  to,
  className,
  title,
  children,
}: {
  to: string | null;
  className?: string;
  title?: string;
  children: ReactNode;
}) =>
  to ? (
    <Link
      className={cn(
        "underline decoration-foreground/25 underline-offset-4 transition-colors hover:decoration-foreground",
        className,
      )}
      title={title}
      to={to}
    >
      {children}
    </Link>
  ) : (
    <span className={className} title={title}>
      {children}
    </span>
  );

export default TextLink;
