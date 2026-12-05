import { formatDistanceToNow } from "date-fns";
import { AlertTriangle, RefreshCw } from "lucide-react";
import { useNavigate } from "react-router-dom";

import { Button } from "@/components/ui/button";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useCreateJob, useLatestScanJob } from "@/hooks/queries/jobs";
import { useUserLibrary } from "@/hooks/queries/libraries";
import { toastRequestError } from "@/libraries/api";
import { cn } from "@/libraries/utils";

interface ResyncButtonProps {
  libraryId: number;
}

export function ResyncButton({ libraryId }: ResyncButtonProps) {
  const navigate = useNavigate();
  const { data, isLoading } = useLatestScanJob(libraryId);
  // A page can outlive its library, or be opened for one this server never
  // had; a resync there has nothing to scan.
  const libraryQuery = useUserLibrary(libraryId);
  const createJob = useCreateJob();

  const latestJob = data?.items[0];
  const isActive =
    latestJob?.status === "pending" || latestJob?.status === "in_progress";
  const isFailed = latestJob?.status === "failed";
  const isCompleted = latestJob?.status === "completed";
  // Show spinning when mutation is pending or job is active
  const showSpinning = createJob.isPending || isActive;

  const handleClick = () => {
    if (isActive || isFailed) {
      navigate(`/admin/jobs/${latestJob?.id}`);
    } else {
      createJob.mutate(
        { payload: { type: "scan", library_id: libraryId, data: {} } },
        {
          onError: (error) => {
            toastRequestError(error, "Failed to start scan");
          },
        },
      );
    }
  };

  const getTooltipContent = () => {
    if (createJob.isPending) {
      return "Starting scan...";
    }
    if (isActive && latestJob) {
      return `Scan started ${formatDistanceToNow(new Date(latestJob.created_at), { addSuffix: true })}`;
    }
    if (isFailed) {
      return "Last scan failed - view logs";
    }
    if (isCompleted && latestJob) {
      return `Last synced ${formatDistanceToNow(new Date(latestJob.updated_at), { addSuffix: true })}`;
    }
    return "Resync library";
  };

  // Offer a resync only for a library the user's libraries confirm, not
  // while that list fails to load.
  if (!libraryQuery.data && !libraryQuery.isLoading) {
    return null;
  }

  if (isLoading || libraryQuery.isLoading) {
    return (
      <Button
        aria-label="Resync library"
        className="h-9 w-9"
        disabled
        size="icon"
        variant="ghost"
      >
        <RefreshCw className="h-4 w-4" />
      </Button>
    );
  }

  return (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            aria-label="Resync library"
            className="h-9 w-9 relative cursor-pointer"
            disabled={createJob.isPending}
            onClick={handleClick}
            size="icon"
            variant="ghost"
          >
            <RefreshCw
              className={cn("h-4 w-4", showSpinning && "animate-spin")}
            />
            {isFailed && (
              <AlertTriangle className="h-3 w-3 text-yellow-500 absolute -top-0.5 -right-0.5" />
            )}
          </Button>
        </TooltipTrigger>
        <TooltipContent>
          <p>{getTooltipContent()}</p>
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}
