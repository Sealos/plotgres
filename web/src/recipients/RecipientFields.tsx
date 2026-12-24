import owned from "../schedules/owned.module.css";
import { describeRecipient } from "../settings/deliveries";
import { Checkbox, TextArea } from "../ui";
import { fieldOf, type Recipients } from "./recipients";

interface RecipientFieldsProps {
  recipients: Recipients;
  hasEmail: boolean;
  /** Below the addresses. */
  hint: string;
  /** What it means if there is no way to send anything. */
  nowhere: string;
  /** Whether it makes sense without an address. */
  optional?: boolean;
}

const groups = [
  { channel: "slack", legend: "Channels of Slack" },
  { channel: "teams", legend: "Microsoft Teams" },
  { channel: "webhook", legend: "Webhooks" },
];

/** Email addresses, and everything else that administrators allow. */
export function RecipientFields({ recipients: { addresses, setAddresses, isChosen, choose, channels }, hasEmail, hint, nowhere, optional = false }: RecipientFieldsProps) {
  return (
    <>
      {hasEmail || addresses !== "" ? (
        <TextArea name="recipients" label="Email addresses" optional={optional} rows={3} value={addresses} onChange={(event) => { setAddresses(event.target.value); }} hint={hint} />
      ) : <p>This Plotgres cannot send email. {channels.length === 0 && nowhere}</p>}
      {groups.map(({ channel, legend }) => ({ legend, channel, all: channels.filter((one) => one.channel === channel) })).filter(({ all }) => all.length > 0).map(({ channel, legend, all }) => (
        <fieldset key={channel} className={owned.choices}>
          <legend>{legend}</legend>
          {all.map((one) => (
            <Checkbox key={one.recipient} name={fieldOf(one)} label={channel === "slack" && one.recipient === "webhook" ? describeRecipient(one) : one.recipient} checked={isChosen(one)}
              onChange={(event) => { choose(one, event.target.checked); }} />
          ))}
        </fieldset>
      ))}
    </>
  );
}
