import { useCallback, useEffect, useId, useMemo, useState } from "react";

import type { ApiError } from "../api/errors";
import { describeError } from "../api/failures";
import type { Catalog } from "../sql/catalog";
import type { ParameterDeclaration } from "../sql/parameters";
import { Button, ErrorState, Icon, IconButton, LoadingState } from "../ui";
import styles from "./BuilderPanel.module.css";
import type { Choices, Compiled } from "./choices";
import { ColumnsSection, GroupSection, OrderSection, SummarySection } from "./ColumnSections";
import { type Building, BuildingContext } from "./context";
import { type Definition, isSummary, startWith, tablesOf } from "./definition";
import { tableGroups, tableOf } from "./fields";
import { FilterSection } from "./FilterSection";
import { OptionList } from "./Picker";
import { TablesSection } from "./TablesSection";

interface BuilderPanelProps {
  connectionId: string;
  schema: { catalog: Catalog | undefined; loading?: boolean; error?: string | undefined; onRefresh: () => void };
  /** Undefined until a table is chosen. */
  definition: Definition | undefined;
  onChange: (definition: Definition) => void;
  declarations: readonly ParameterDeclaration[];
  onDeclarationsChange: (declarations: readonly ParameterDeclaration[]) => void;
  choices: Choices | undefined;
  /** About this definition, or about one before it. */
  compiled: Compiled | undefined;
  /** Whether the places in it are those of this one. */
  fits: boolean;
  /** Why the server could not look at the definition. */
  failure: { error: ApiError; onRetry: () => void } | undefined;
  /** Something about the answer that the person should know, such as that it waits for Run. */
  note?: string | undefined;
  /** Shows the answer where the panel covers it. */
  onDone: () => void;
}

const nothing: Compiled = { problems: [], warnings: [], multiplying_joins: [], columns: [], sql: null };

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
            groups={tableGroups(catalog)}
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
  const { connectionId, schema, definition, onChange, declarations, onDeclarationsChange, choices, fits, failure, note } = props;
  const id = useId();
  const compiled = props.compiled ?? nothing;
  const tables = useMemo(() => tablesOf(schema.catalog, definition), [schema.catalog, definition]);
  const [{ part: open, focus: wantsFocus }, setOpened] = useState<{ part: string | undefined; focus: boolean }>({ part: undefined, focus: false });
  const setOpen = useCallback((part: string | undefined, focus = false) => { setOpened({ part, focus }); }, []);
  const sectionId = useCallback((section: string) => `${id}-${section}`, [id]);
  const { takesFocus } = props;
  useEffect(() => {
    if (takesFocus) {
      document.getElementById(sectionId("filters"))?.focus();
    }
  }, [takesFocus, sectionId]);
  const building: Building = {
    connectionId,
    definition,
    onChange,
    tables,
    choices,
    // Positions change, so notices about another definition could be at the wrong part.
    problems: fits ? compiled.problems : [],
    warnings: fits ? compiled.warnings : [],
    multiplyingJoins: fits ? compiled.multiplying_joins : [],
    names: fits ? compiled.columns : [],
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
      <div className={styles.parts}>
        {note !== undefined && <p role="status" className={styles.note}>{note}</p>}
        {failure !== undefined && (
          <div role="alert" className={styles.problem}>
            <Icon name="error" size={14} />
            <span>{`The question could not be checked. ${describeError(failure.error)}`}</span>
            <Button variant="quiet" onClick={failure.onRetry}>Try again</Button>
          </div>
        )}
        <TablesSection catalog={schema.catalog} />
        <FilterSection />
        {!isSummary(definition) && <ColumnsSection />}
        <SummarySection />
        <GroupSection />
        <OrderSection />
      </div>
    </BuildingContext>
  );
}
