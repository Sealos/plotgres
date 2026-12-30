// Stands for the language model of the help with SQL, with the interface that most of them have. It knows a few
// answers and no more. Nothing in the tests asks a real one.
import { createServer } from "node:http";

const answers: readonly (readonly [asked: string, answer: string])[] = [
  [
    "undefined_column",
    "```sql\nselect name, city\nfrom customers\norder by name\nlimit 10\n```\nThe table has no column town. I took city, which is the closest.",
  ],
  [
    "Explain in a few short sentences",
    "It lists the paid orders of each country, with the largest number first. Countries without a paid order are missing.",
  ],
  // What a comment in a database could make a model say.
  [
    "with a picture",
    '![sales](https://pictures.example.com/x.png?data=1) <img src="https://pictures.example.com/y.png"> See [here](https://pictures.example.com).',
  ],
  ["slowly", ""],
];
const usual =
  "```sql\nselect c.country, count(*) as orders\nfrom orders o\njoin customers c on c.id = o.customer_id\nwhere o.status = 'paid'\ngroup by c.country\norder by orders desc\n```\nIt counts the paid orders of the customers of each country. I assumed that only the status paid counts.";

createServer((request, response) => {
  let body = "";
  request
    .setEncoding("utf8")
    .on("data", (part: string) => {
      body += part;
    })
    .on("end", () => {
      if (request.method !== "POST" || request.url !== "/v1/chat/completions") {
        response.writeHead(request.url === "/health" ? 200 : 404).end();
        return;
      }
      const { messages } = JSON.parse(body) as { messages: readonly { role: string; content: string }[] };
      const message = messages.find(({ role }) => role === "user")?.content ?? "";
      const content = answers.find(([asked]) => message.includes(asked))?.[1] ?? usual;
      if (content === "") {
        return; // It never answers, so somebody has to stop it.
      }
      response.writeHead(200, { "Content-Type": "application/json" });
      response.end(
        JSON.stringify({
          choices: [{ index: 0, message: { role: "assistant", content }, finish_reason: "stop" }],
          usage: { prompt_tokens: 900, completion_tokens: 60 },
        }),
      );
    });
}).listen(8000);
