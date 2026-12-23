import { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";

import type { ApiError } from "../api/errors";
import { describeError } from "../api/failures";
import type { PublicTables } from "../schema/publicTables";
import type { Catalog } from "../sql/catalog";
import type { ParameterDeclaration } from "../sql/parameters";
import { Button, ErrorState, Icon, IconButton, LoadingState } from "../ui";
import styles from "./BuilderPanel.module.css";
import type { Choices, Compiled } from "./choices";
import { ColumnsSection, GroupSection, OrderSection, SummarySection } from "./ColumnSections";
import { type Building, BuildingContext, type Focus } from "./context";
import { type Definition, isSummary, startWith, tablesOf } from "./definition";
import { tableGroups, tableOf } from "./fields";
import { FilterSection } from "./FilterSection";
import { FormulaSection } from "./FormulaSection";
import { OptionList } from "./Picker";
import { TablesSection } from "./TablesSection";

interface BuilderPanelProps {
  connectionId: string;
  schema: { catalog: Catalog | undefined; loading?: boolean; error?: string | undefined; onRefresh: () => void; publicTables?: PublicTables };
  /** Undefined until a table is chosen. */
  definition: Definition | undefined;
  onChange: (definition: Definition) => void;
  declarations: readonly ParameterDeclaration[];
  onDeclarationsChange: (declarations: readonly ParameterDeclaration[]) => void;
  choices: Choices | undefined;
  /** Whether they are about these tables, and not about those before. */
  areChoicesCurrent: boolean;
  /** About this definition, or about one before it. */
  compiled: Compiled | undefined;
  /** Whether the places in it are those of this one. */
  fits: boolean;
  /** Whether the rows on the screen are the answer to this definition. */
  isAnswered: boolean;
  /** Why the server could not look at the definition. */
  failure: { error: ApiError; onRetry: () => void } | undefined;
  /** Something about the answer that the person should know, such as that it waits for Run. */
  note?: string | undefined;
  /** The part whose settings are open. It is kept outside, because the panel goes away when it is hidden. */
  open: string | undefined;
  onOpen: (part: string | undefined) => void;
  /** Moves the focus to the first setting of the open part. `onFollowed` says that this happened. */
  wanted?: object | undefined;
  onFollowed?: () => void;
  /** Shows the answer where the panel covers it. */
  onDone: () => void;
}

const nothing: Compiled = { problems: [], warnings: [], columns: [], sql: null };

/** How a question is built: a table, and what is done with its rows, in the order in which it happens. */
export function BuilderPanel(props: BuilderPanelProps) {
  const { schema, definition, onChange, onDone } = props;
  const { catalog } = schema;
  /** Whether the table was just chosen here, in a list that is gone now. */
  const [hasChosen, setHasChosen] = useState(false);
  let content;
  if (definition !== undefined) {
    content = <Parts {...props} definition={definition} takesFocus={hasChosen} />;
  } else if (catalog !== undefined) {
    content = (
      <>
        <h2 className={styles.start}>Choose a table</h2>
        <div className={styles.tables}>
          <OptionList
            label="Search tables"
            groups={tableGroups(catalog, schema.publicTables)}
            empty="The connection cannot read any table."
            autoFocus
            onChoose={(key) => {
              const found = tableOf(catalog, key);
              if (found !== undefined) {
                setHasChosen(true);
                onChange(startWith(found.schema, found.table));
                onDone();
              }
            }}
          />
        </div>
      </>
    );
  } else if (schema.error === undefined) {
    content = <LoadingState>Reading the tables</LoadingState>;
  }
  return (
    <section aria-label="Question" className={styles.panel}>
      {schema.error !== undefined && (
        <ErrorState title="The tables could not be read" action={<Button onClick={schema.onRefresh} pending={schema.loading ?? false}>Try again</Button>}>
          {schema.error}
        </ErrorState>
      )}
      {catalog?.truncated === true && (
        <p className={styles.warning}><Icon name="warning" size={14} />This database has too many tables to show all of them.</p>
      )}
      {content}
      <footer className={styles.footer}>
        <span>{catalog !== undefined && "Something is missing?"}</span>
        <IconButton icon="refresh" label="Read the tables again" pending={schema.loading ?? false} onClick={schema.onRefresh} />
      </footer>
    </section>
  );
}

function Parts(props: BuilderPanelProps & { definition: Definition; takesFocus: boolean }) {
  const { connectionId, schema, definition, onChange, declarations, onDeclarationsChange, choices, areChoicesCurrent, fits, failure, note } = props;
  const id = useId();
  const compiled = props.compiled ?? nothing;
  const tables = useMemo(() => tablesOf(schema.catalog, definition), [schema.catalog, definition]);
  const { open, onOpen } = props;
  const [wantsFocus, setWantsFocus] = useState<Focus>(false);
  const setOpen = useCallback((part: string | undefined, focus: Focus = false) => {
    onOpen(part);
    setWantsFocus(focus);
  }, [onOpen]);
  const { wanted, onFollowed } = props;
  const [followed, setFollowed] = useState<object>();
  if (followed !== wanted) {
    setFollowed(wanted);
    // Once it was followed, the next one has to move the focus again.
    setWantsFocus(wanted !== undefined);
  }
  useEffect(() => {
    if (wanted !== undefined) {
      onFollowed?.();
    }
  }, [wanted, onFollowed]);
  const sectionId = useCallback((section: string) => `${id}-${section}`, [id]);
  const { takesFocus } = props;
  useEffect(() => {
    if (takesFocus) {
      document.getElementById(sectionId("filters"))?.focus();
    }
  }, [takesFocus, sectionId]);
  // Some controls go away when they are used, such as the one that repairs a column. The
  // focus then goes to what they belonged to, and not to the start of the page.
  const focused = useRef<{ control: Element; item: Element | null; section: Element | null }>(undefined);
  useEffect(() => {
    const last = focused.current;
    if (last !== undefined && !last.control.isConnected && document.activeElement === document.body) {
      const place = [last.item, last.section].find((each) => each?.isConnected === true);
      // The section of the formulas goes away with the last of them.
      (place?.querySelector("button") ?? document.getElementById(sectionId("filters")))?.focus();
    }
  });
  const said = [
    ...(fits ? compiled.problems : []),
    ...(fits ? compiled.warnings : []),
  ].map(({ message }) => message);
  const building: Building = {
    connectionId,
    definition,
    onChange,
    tables,
    choices,
    // Positions change, so notices about another definition could be at the wrong part.
    problems: fits ? compiled.problems : [],
    warnings: fits ? compiled.warnings : [],
    joinSuggestions: areChoicesCurrent ? (choices?.joins ?? []) : [],
    multiplyingJoins: areChoicesCurrent ? choices?.multiplying_joins : undefined,
    names: fits ? compiled.columns : [],
    isAnswered: props.isAnswered,
    declarations,
    onDeclarationsChange,
    open,
    setOpen,
    wantsFocus,
    sectionId,
    focusSection: (section) => { document.getElementById(sectionId(section))?.focus(); },
  };
  return (
    <BuildingContext value={building}>
      <div
        className={styles.parts}
        onFocus={({ target }) => {
          focused.current = { control: target, item: target.closest("li"), section: target.closest("section") };
        }}
      >
        {/* They appear a moment after a change, away from the focus. */}
        <p role="status" className="visually-hidden">{[...new Set(said)].join(" ")}</p>
        {note !== undefined && <p role="status" className={styles.note}>{note}</p>}
        {failure !== undefined && (
          <div role="alert" className={styles.problem}>
            <Icon name="error" size={14} />
            <span>{`The question could not be checked. ${describeError(failure.error)}`}</span>
            <Button variant="quiet" onClick={failure.onRetry}>Try again</Button>
          </div>
        )}
        <TablesSection catalog={schema.catalog} publicTables={schema.publicTables} />
        <FormulaSection />
        <FilterSection />
        {!isSummary(definition) && <ColumnsSection />}
        <SummarySection />
        <GroupSection />
        <OrderSection />
      </div>
    </BuildingContext>
  );
}
