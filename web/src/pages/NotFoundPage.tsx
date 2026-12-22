import { LinkButton } from "../app/LinkButton";
import { PageHeader } from "../shell/AppShell";
import { usePageTitle } from "../ui/usePageTitle";

export function NotFoundPage() {
  usePageTitle("Page not found");
  return (
    <>
      <PageHeader
        title="Page not found"
        description="There is nothing at this address, or your role does not include it."
      />
      <LinkButton to="/">Go to the start page</LinkButton>
    </>
  );
}
