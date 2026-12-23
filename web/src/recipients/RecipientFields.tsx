import owned from "../schedules/owned.module.css";
import { describeRecipient } from "../settings/deliveries";
import { Checkbox, TextArea } from "../ui";
import type { Recipients } from "./recipients";

interface RecipientFieldsProps {
  recipients: Recipients;
  hasEmail: boolean;
  /** Below the addresses. */
  hint: string;
  /** What it means if there is neither email nor Slack. */
  nowhere: string;
  /** Whether it makes sense without an address. */
  optional?: boolean;
}

/** Email addresses, and the channels of Slack that may be used. */
export function RecipientFields({ recipients: { addresses, setAddresses, chosen, setChosen, channels }, hasEmail, hint, nowhere, optional = false }: RecipientFieldsProps) {
  return (
    <>
      {hasEmail || addresses !== "" ? (
        <TextArea name="recipients" label="Email addresses" optional={optional} rows={3} value={addresses} onChange={(event) => { setAddresses(event.target.value); }} hint={hint} />
      ) : <p>This Plotgres cannot send email. {channels.length === 0 && nowhere}</p>}
      {channels.length > 0 && (
        <fieldset className={owned.choices}>
          <legend>Channels of Slack</legend>
          {channels.map((channel) => (
            <Checkbox key={channel} name={`slack ${channel}`} label={channel === "webhook" ? describeRecipient({ channel: "slack", recipient: channel }) : channel} checked={chosen.includes(channel)}
              onChange={(event) => { setChosen(event.target.checked ? [...chosen, channel] : chosen.filter((other) => other !== channel)); }} />
          ))}
        </fieldset>
      )}
    </>
  );
}
