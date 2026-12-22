import { LinkButton } from "../app/LinkButton";
import { EmptyState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";

export function NotFoundPage() {
  usePageTitle("Page not found");
  return (
    <EmptyState title="Page not found" action={<LinkButton to="/">Go to the start page</LinkButton>}>
      There is nothing at this address, or your role does not include it.
    </EmptyState>
  );
}
