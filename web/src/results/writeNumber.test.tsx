import { render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { Figures } from "../dashboards/Figures";
import { rangeToText } from "./clipboard";
import { ResultsTable } from "./ResultsTable";
import { viewOf } from "./looks";
import { isReference, resultFromColumns } from "./resultSet";

// The language is read when the page loads.
vi.hoisted(() => { Object.defineProperty(navigator, "language", { value: "de-DE" }); });

const cellsOf = (name: string, values: string[]) => {
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(900);
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(900);
  vi.spyOn(Element.prototype, "scrollHeight", "get").mockReturnValue(10_000);
  vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(10_000);
  const result = resultFromColumns([{ name, type: "numeric" }], [values]);
  const { unmount } = render(<ResultsTable result={result} label="Numbers" />);
  const texts = within(screen.getByRole("grid")).getAllByRole("gridcell").map(({ textContent }) => textContent);
  unmount();
  return { texts, copied: rangeToText(result, { top: 0, bottom: values.length - 1, left: 0, right: 0 }) };
};

it("writes every number of a column with the marks of the language, and copies the text of PostgreSQL", () => {
  const tiny = `0.${"0".repeat(21)}5`;
  const { texts, copied } = cellsOf("total", ["1.234", "12345.5", "-0.50", "1994", "NaN", tiny, "12345.0000000000000000000001", "3.2e-25", "1e+20"]);
  expect(texts).toEqual(["1,234", "12.345,5", "-0,50", "1994", "NaN", tiny.replace(".", ","), "12.345,0000000000000000000001", "3,2e-25", "1e+20"]);
  expect(copied).toContain("12345.5");
  expect(copied).not.toContain(",");
});

it("keeps the digits of a reference together, with the same mark before its decimals", () => {
  expect(cellsOf("orderid", ["1004233", "1004233.5"]).texts).toEqual(["1004233", "1004233,5"]);
});

it("writes key figures alike", () => {
  render(<Figures result={viewOf(resultFromColumns([{ name: "total", type: "numeric" }, { name: "customerid", type: "bigint" }], [["1234.5"], ["1004233"]]))} />);
  expect(screen.getAllByRole("definition").map(({ textContent }) => textContent)).toEqual(["1.234,5", "1004233"]);
});

it.each([
  "id", "ID", "order_id", "orderid", "customerid", "orderId", "userID", "Order ID", "webid", "jobId", "gridId", "zip", "zipcode", "customerzip", "country_code", "postcode", "barcode", "year", "birthyear", "Fiscal Year", "order_number", "invoiceNo", "version",
])("takes %s for a reference", (name) => { expect(isReference(name)).toBe(true); });

it.each([
  "paid", "amount_paid", "amountPaid", "totalpaid", "unpaid", "valid", "invalid", "bid", "highest_bid", "highestBid", "aid", "void", "grid", "covid", "size_gzip", "sales_per_year", "years", "casino", "total", "idle", "codes", "zipped",
])("takes %s for an amount", (name) => { expect(isReference(name)).toBe(false); });
