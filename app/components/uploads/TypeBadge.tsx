import { Badge } from "@/components/ui/badge";
import { fileTypeLabel } from "@/utils/format";

// A shared minimum width lines up the names beside the badges.
export const TypeBadge = ({ type }: { type: string | null }) => (
  <Badge className="min-w-12 shrink-0 font-mono text-[10px]" variant="outline">
    {type ? fileTypeLabel(type) : "?"}
  </Badge>
);
