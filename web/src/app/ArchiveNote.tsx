/** What happens to something that is deleted, for the dialog that asks. */
export const ArchiveNote = ({ hasQuestion }: { hasQuestion: boolean }) => (
  <p>
    You can restore it from the archive of the library.
    {hasQuestion && " Until then, the cards of a question say that it is in the archive, and its schedule and alerts stand still."}
  </p>
);
