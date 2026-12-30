import { Picker } from "../builder/Picker";
import owned from "../schedules/owned.module.css";
import { describeRecipient } from "../settings/deliveries";
import { useSession } from "../session/session";
import { Button, Checkbox, TextArea } from "../ui";
import { addressesIn, fieldOf, type Recipients, usePeople } from "./recipients";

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
export function RecipientFields({
  recipients: { addresses, setAddresses, add, isChosen, choose, channels },
  hasEmail,
  hint,
  nowhere,
  optional = false,
}: RecipientFieldsProps) {
  return (
    <>
      {hasEmail || addresses !== "" ? (
        <>
          <TextArea
            name="recipients"
            label="Email addresses"
            optional={optional}
            rows={3}
            value={addresses}
            onChange={(event) => {
              setAddresses(event.target.value);
            }}
            hint={hint}
          />
          <AddPeople known={addressesIn(addresses)} onAdd={add} />
        </>
      ) : (
        <p>Plotgres is not set up to send email. {channels.length === 0 && nowhere}</p>
      )}
      {groups
        .map(({ channel, legend }) => ({ legend, channel, all: channels.filter((one) => one.channel === channel) }))
        .filter(({ all }) => all.length > 0)
        .map(({ channel, legend, all }) => (
          <fieldset key={channel} className={owned.choices}>
            <legend>{legend}</legend>
            {all.map((one) => (
              <Checkbox
                key={one.recipient}
                name={fieldOf(one)}
                label={channel === "slack" && one.recipient === "webhook" ? describeRecipient(one) : one.recipient}
                checked={isChosen(one)}
                onChange={(event) => {
                  choose(one, event.target.checked);
                }}
              />
            ))}
          </fieldset>
        ))}
    </>
  );
}

/** Those who are not there yet: this person with one click, and others from a list. */
function AddPeople({ known, onAdd }: { known: readonly string[]; onAdd: (address: string) => void }) {
  const { user } = useSession();
  const isMissing = ({ email }: { email: string }) =>
    !known.some((address) => address.toLowerCase() === email.toLowerCase());
  const people = usePeople().filter(isMissing);
  const [me, others] = [
    people.find(({ email }) => email === user.email),
    people.filter(({ email }) => email !== user.email),
  ];
  return me === undefined && others.length === 0 ? null : (
    <div className={owned.try}>
      {me !== undefined && (
        <Button
          onClick={() => {
            onAdd(me.email);
          }}
        >
          Add me
        </Button>
      )}
      {others.length > 0 && (
        <Picker
          label="Search people"
          empty="Everyone is already there."
          groups={[
            {
              label: "People of this Plotgres",
              options: others.map(({ name, email }) => ({ key: email, label: name, description: email })),
            },
          ]}
          onChoose={onAdd}
          trigger={(props) => (
            <Button {...props} icon="user">
              Add a person
            </Button>
          )}
        />
      )}
    </div>
  );
}
