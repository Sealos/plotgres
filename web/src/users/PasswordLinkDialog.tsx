import { useRef } from "react";

import { fromElsewhere } from "../address";
import type { PasswordLink } from "../api/types";
import { exactTime } from "../app/time";
import { copyText } from "../results/clipboard";
import { Button, Dialog, TextField, useToast } from "../ui";

export interface NewPasswordLink {
  name: string;
  link: PasswordLink;
}

/** The only time that a link is shown: the server has just its hash. */
export function PasswordLinkDialog({
  created,
  onClose,
}: {
  created: NewPasswordLink | undefined;
  onClose: () => void;
}) {
  return (
    <Dialog
      open={created !== undefined}
      title={`Give ${created?.name ?? "them"} this link`}
      loses="The link is not shown again. You can create a new one."
      onClose={onClose}
      actions={<Button onClick={onClose}>Done</Button>}
    >
      {created !== undefined && <LinkDetails {...created} />}
    </Dialog>
  );
}

function LinkDetails({ name, link: { token, expires_at } }: NewPasswordLink) {
  const toast = useToast();
  const field = useRef<HTMLInputElement>(null);

  async function copy(address: string) {
    try {
      await copyText(address);
      toast("success", "The link was copied.");
    } catch {
      field.current?.select();
      toast("error", "The browser refused to copy. The link is selected, so copy it with the keyboard.");
    }
  }

  // After the #, so that it reaches neither the log of a proxy nor another site.
  const address = fromElsewhere(`/choose-password#${token}`);
  return (
    <>
      <p>
        With it, {name} chooses a password. Plotgres does not send it: use a way that only {name} can read, because
        anyone who has the link can use it.
      </p>
      <TextField
        ref={field}
        name="link"
        label="Link"
        code
        readOnly
        value={address}
        onFocus={(event) => {
          event.target.select();
        }}
        hint={`Works once, until ${exactTime(expires_at)}. It is not shown again, but you can create a new one.`}
      />
      <div>
        <Button
          variant="primary"
          icon="copy"
          data-autofocus
          onClick={() => {
            void copy(address);
          }}
        >
          Copy link
        </Button>
      </div>
    </>
  );
}
