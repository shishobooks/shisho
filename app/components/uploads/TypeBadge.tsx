import { Badge } from "@/components/ui/badge";
import { fileTypeLabel } from "@/utils/format";

// A shared minimum width lines up the names beside the badges.
// A label, such as "M4B 2", tells two files of one format apart, and a
// count, as "M4B ×2", says how many a Book has.
export const TypeBadge = ({
  type,
  label,
  count = 1,
}: {
  type: string | null;
  label?: string;
  count?: number;
}) => {
  const name = label ?? (type ? fileTypeLabel(type) : "?");
  return (
    <Badge
      className="min-w-12 shrink-0 font-mono text-[10px]"
      variant="outline"
    >
      {count > 1 ? `${name} ×${count.toLocaleString()}` : name}
    </Badge>
  );
};
