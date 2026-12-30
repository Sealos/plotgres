/* Two people with other rows than the visitor, and a way to look as each of them. */
import { demoPeople } from "../../src/demo";
import type { Call } from "./example";

type Request = (method: string, path: string, body?: object) => Promise<{ id: string }>;
interface Account {
  email: string;
  password: string;
}

const names = demoPeople.map(({ name }) => `**See as ${name}**`).join(" or ");
const text = `Everyone who opens this dashboard sees only their own visits: a policy in the database decides it. The connection "Visits" tells the database who asks.
Click your account, **Visitor**, in the navigation and choose ${names}. On a phone, it is under **More**. Then open **My visits** again.`;

/** Everything of this example, made by the operator. Returns the identifier of the dashboard. `connection` has the settings of one to the shop. */
export async function addPeople(request: Request, connection: object) {
  for (const { name, email } of demoPeople) {
    await request("POST", "/api/users", { name, email, role: "viewer", password: "nobody signs in with it" });
  }
  const { id: connectionId } = await request("POST", "/api/connections", {
    ...connection,
    name: "Visits",
    default_access: "view",
    expose_user_identity: true,
  });
  const looks = {
    x_column: null,
    group_column: null,
    stacked: false,
    show_legend: false,
    show_labels: false,
    series: [] as object[],
  };
  const { id: visits } = await request("POST", "/api/questions", {
    connection_id: connectionId,
    name: "My next visits",
    description: "Only your own",
    kind: "sql",
    parameters: [],
    sql: "SELECT planned_on AS day, customer, country, expected\nFROM visits\nORDER BY planned_on",
    visualization: { ...looks, type: "table" },
  });
  const { id: expected } = await request("POST", "/api/questions", {
    connection_id: connectionId,
    name: "Expected orders by country",
    description: "",
    kind: "sql",
    parameters: [],
    sql: "SELECT country, sum(expected) AS expected\nFROM visits\nGROUP BY country\nORDER BY expected DESC",
    visualization: {
      ...looks,
      type: "bar",
      x_column: "country",
      show_labels: true,
      series: [{ column: "expected", label: "Expected", color: null }],
    },
  });
  const card = (question_id: string, x: number, width: number) => ({
    kind: "question",
    question_id,
    title: "",
    x,
    y: 2,
    width,
    height: 6,
  });
  const { id } = await request("POST", "/api/dashboards", {
    name: "My visits",
    description: "Each person sees their own rows",
    refresh_seconds: null,
    filters: [],
    cards: [
      { kind: "text", title: "", body: text, x: 0, y: 0, width: 12, height: 2 },
      card(visits, 0, 7),
      card(expected, 7, 5),
    ],
  });
  return id;
}

/** Somewhat less than a look of the server, which would end in the session of the operator. */
const lookTime = 14.5 * 60_000;

/**
 * The visitor is no administrator, and in an installation only administrators can look as somebody else. So the operator
 * does it for them, and the visitor is signed in again afterwards.
 */
export function createLooks(call: Call, operator: Account, visitor: Account) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const end = async () => {
    clearTimeout(timer);
    await call("DELETE", "/api/session");
    return call("POST", "/api/session", visitor);
  };
  const begin = async (email: string) => {
    await call("POST", "/api/session", operator);
    const { users = [] } = (await call("GET", "/api/users")).body as { users?: { id: string; email: string }[] };
    const answer = await call("POST", "/api/look", { user_id: users.find((user) => user.email === email)?.id ?? "" });
    if (answer.status >= 300) {
      await end();
    } else {
      timer = setTimeout(() => {
        void end();
      }, lookTime);
    }
    return answer;
  };
  return {
    /** Answers the two requests of the web app about it, and no other one. */
    answer: (method: string, path: string, body: Uint8Array | null): ReturnType<Call> | undefined => {
      if (path !== "/api/look") {
        return undefined;
      }
      if (method === "DELETE") {
        return end().then((answer) => (answer.status === 200 ? { status: 204, body: {} } : answer));
      }
      return begin((JSON.parse(new TextDecoder().decode(body ?? new Uint8Array())) as { user_id: string }).user_id);
    },
  };
}
