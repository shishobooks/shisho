import { formatDistanceToNow } from "date-fns";
import { Briefcase, RefreshCw } from "lucide-react";
import { useCallback } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "sonner";

import EmptyState from "@/components/library/EmptyState";
import LoadingSpinner from "@/components/library/LoadingSpinner";
import PaginationFooter, {
  type PageChangeHandler,
} from "@/components/library/PaginationFooter";
import QueryError from "@/components/library/QueryError";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCreateJob, useJobs } from "@/hooks/queries/jobs";
import { useCan, useHasAllLibraryAccess } from "@/hooks/useCan";
import { usePageTitle } from "@/hooks/usePageTitle";
import { toastRequestError } from "@/libraries/api";
import { parsePageParam } from "@/libraries/pagination";
import { cn } from "@/libraries/utils";
import { JobStatusInProgress, JobTypeScan, type Job } from "@/types";
import { formatElapsed, formatShowingRange } from "@/utils/format";

const JOBS_PER_PAGE = 20;

const getStatusColor = (status: string) => {
  switch (status) {
    case "completed":
      return "bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400";
    case "in_progress":
      return "bg-blue-100 text-blue-800 dark:bg-blue-900/30 dark:text-blue-400";
    case "pending":
      return "bg-yellow-100 text-yellow-800 dark:bg-yellow-900/30 dark:text-yellow-400";
    case "failed":
      return "bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-400";
    default:
      return "bg-muted text-muted-foreground";
  }
};

interface JobRowProps {
  job: Job;
}

const JobRow = ({ job }: JobRowProps) => (
  <Link
    className="flex items-center justify-between py-3 md:py-4 px-4 md:px-6 hover:bg-muted/50 transition-colors"
    to={`/admin/jobs/${job.id}`}
  >
    <div className="flex-1 min-w-0">
      <div className="flex items-center gap-2 md:gap-3 flex-wrap">
        <span className="font-medium text-foreground text-sm md:text-base">
          {job.type}
        </span>
        <Badge className={getStatusColor(job.status)} variant="secondary">
          {job.status === JobStatusInProgress ? "running" : job.status}
        </Badge>
      </div>
      <div className="flex flex-col sm:flex-row sm:items-center gap-1 sm:gap-4 mt-1 text-xs md:text-sm text-muted-foreground">
        <span>
          Started{" "}
          {formatDistanceToNow(new Date(job.created_at), { addSuffix: true })}
        </span>
        {job.status === JobStatusInProgress && job.created_at && (
          <span>Running for {formatElapsed(job.created_at)}</span>
        )}
        {(job.status === "completed" || job.status === "failed") &&
          job.created_at &&
          job.updated_at && (
            <span>Took {formatElapsed(job.created_at, job.updated_at)}</span>
          )}
      </div>
    </div>
  </Link>
);

const AdminJobs = () => {
  usePageTitle("Background Jobs");

  const [searchParams, setSearchParams] = useSearchParams();
  const currentPage = parsePageParam(searchParams.get("page"));

  const jobsQuery = useJobs({
    limit: JOBS_PER_PAGE,
    offset: (currentPage - 1) * JOBS_PER_PAGE,
  });
  const { data, isLoading, refetch, isEnabled } = jobsQuery;
  const createJobMutation = useCreateJob();

  // Trigger Scan scans every library, which needs access to all of them.
  const canWriteJobs = useCan("jobs:write");
  const hasAllLibraryAccess = useHasAllLibraryAccess();
  const canCreateJobs = canWriteJobs && hasAllLibraryAccess;
  const total = data?.total ?? 0;
  const totalPages = Math.ceil(total / JOBS_PER_PAGE);
  const showing = formatShowingRange(
    (currentPage - 1) * JOBS_PER_PAGE,
    JOBS_PER_PAGE,
    total,
    "job",
    "jobs",
  );

  const handlePageChange: PageChangeHandler = (page, options) => {
    const newSearchParams = new URLSearchParams(searchParams);
    newSearchParams.set("page", page.toString());
    setSearchParams(newSearchParams, options);
  };

  const handleTriggerSync = useCallback(async () => {
    try {
      await createJobMutation.mutateAsync({
        payload: { type: JobTypeScan, data: {} },
      });
      toast.success("Library scan started");
    } catch (error) {
      toastRequestError(error, "Failed to start scan");
    }
  }, [createJobMutation]);

  if (isLoading) {
    return <LoadingSpinner />;
  }

  const jobs = data?.items ?? [];

  return (
    <div>
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4 mb-6 md:mb-8">
        <div>
          <h1 className="text-2xl font-semibold mb-1 md:mb-2">
            Background Jobs
          </h1>
          <p className="text-sm md:text-base text-muted-foreground">
            View and manage background processing tasks.
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <Button
            aria-label="Refresh"
            onClick={() => {
              // refetch() runs even a disabled query, so respect its gate.
              if (isEnabled) refetch();
            }}
            size="sm"
            variant="outline"
          >
            <RefreshCw className="h-4 w-4 sm:mr-2" />
            <span className="hidden sm:inline">Refresh</span>
          </Button>
          {canCreateJobs && (
            <Button
              aria-label="Trigger Scan"
              disabled={createJobMutation.isPending}
              onClick={handleTriggerSync}
              size="sm"
            >
              <RefreshCw
                className={cn(
                  "h-4 w-4 sm:mr-2",
                  createJobMutation.isPending && "animate-spin",
                )}
              />
              <span className="hidden sm:inline">Trigger Scan</span>
            </Button>
          )}
        </div>
      </div>

      {jobsQuery.error && !data ? (
        <QueryError fallback="Failed to load jobs" query={jobsQuery} />
      ) : total === 0 ? (
        <EmptyState
          description="Jobs are background tasks like library scans and bulk downloads. They show up here while they run and after they finish."
          icon={Briefcase}
          title="No jobs yet"
        />
      ) : (
        <>
          {showing && (
            <div className="mb-4 text-sm text-muted-foreground">{showing}</div>
          )}

          <div className="border border-border rounded-md divide-y divide-border">
            {jobs.map((job) => (
              <JobRow job={job} key={job.id} />
            ))}
          </div>

          <PaginationFooter
            className="mt-6"
            currentPage={currentPage}
            onPageChange={handlePageChange}
            totalIsCurrent={!jobsQuery.isPlaceholderData}
            totalPages={totalPages}
          />
        </>
      )}
    </div>
  );
};

export default AdminJobs;
