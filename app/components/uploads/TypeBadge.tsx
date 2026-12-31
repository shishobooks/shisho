import { Badge } from "@/components/ui/badge";
import { fileTypeLabel } from "@/utils/format";

// A shared minimum width lines up the names beside the badges.
// A label, such as "M4B 2", tells two files of one format apart.
export const TypeBadge = ({
  type,
  label,
}: {
  type: string | null;
  label?: string;
}) => (
  <Badge className="min-w-12 shrink-0 font-mono text-[10px]" variant="outline">
    {label ?? (type ? fileTypeLabel(type) : "?")}
  </Badge>
);
