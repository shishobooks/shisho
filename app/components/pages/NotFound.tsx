import { Compass } from "lucide-react";
import { Link } from "react-router-dom";

import EmptyState from "@/components/library/EmptyState";
import TopNav from "@/components/library/TopNav";
import { Button } from "@/components/ui/button";
import { ContentWidth } from "@/contexts/ContentWidth";
import { usePageTitle } from "@/hooks/usePageTitle";

/** The message alone, for a layout that brings its own nav. */
export const NotFoundMessage = () => {
  usePageTitle("Page not found");
  return (
    <EmptyState
      action={
        <Button asChild size="sm" variant="outline">
          <Link to="/">Go home</Link>
        </Button>
      }
      description="Nothing is at this address. Check it for a typo."
      headingLevel={1}
      icon={Compass}
      title="Page not found"
    />
  );
};

/** What a URL no route matches shows. */
const NotFound = () => (
  <div>
    <TopNav />
    <ContentWidth className="px-4 py-4 md:px-6 md:py-8">
      <NotFoundMessage />
    </ContentWidth>
  </div>
);

export default NotFound;
