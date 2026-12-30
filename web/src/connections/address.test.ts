import { describe, expect, it } from "vitest";

import { looksLikeAddress, readAddress } from "./address";

const plain = { host: "db.example.com", port: 5432, database: "shop", username: "reader", password: "", notes: [] };

describe("the address of a database", () => {
  it.each([
    ["postgres://reader@db.example.com/shop", plain],
    [
      "postgresql://reader:s3cret@db.example.com:6432/shop?sslmode=require",
      { ...plain, port: 6432, password: "s3cret", tlsMode: "require" },
    ],
    ["  psql 'postgres://reader:s3cret@db.example.com/shop'\n", { ...plain, password: "s3cret" }],
    ['DATABASE_URL="postgres://reader:a%40b%2Fc%25@db.example.com/shop"', { ...plain, password: "a@b/c%" }],
    ["postgres://reader:a@b:c@db.example.com/shop", { ...plain, password: "a@b:c" }],
    ["jdbc:postgresql://db.example.com/shop?user=reader&password=x%20y", { ...plain, password: "x y" }],
    ["postgres://reader@[2001:db8::1]:5433/shop", { ...plain, host: "2001:db8::1", port: 5433 }],
    ["postgresql+psycopg2://reader:s3cret@db.example.com/shop", { ...plain, password: "s3cret" }],
    ["reader:s3cret@db.example.com:6432/shop", { ...plain, port: 6432, password: "s3cret" }],
    ["postgres://reader@db.example.com", { ...plain, database: "reader" }],
    ["postgres://db.example.com/K%C3%A4se", { ...plain, username: "", database: "Käse" }],
  ])("is read from %s", (text, expected) => {
    expect(readAddress(text)).toEqual(expected);
  });

  it("never chooses a mode that can go without encryption, and says what it leaves out", () => {
    const read = readAddress("postgres://reader@db.example.com/shop?sslmode=prefer&options=project%3Dsecret");
    expect(read).toMatchObject({
      host: "db.example.com",
      notes: [expect.stringContaining("Choose the TLS mode"), "Its other settings are left out."],
    });
    expect(read).not.toHaveProperty("tlsMode");
    expect(JSON.stringify(read)).not.toContain("secret");
  });

  it.each([
    "postgres://reader:hunter/2@db.example.com/shop",
    "postgres://reader:12/hunter@db.example.com/shop",
    "postgres://reader:hunter#2@db.example.com/shop",
    "postgres://reader:hunter?2@db.example.com/shop",
    "postgres://reader:hunter 2@db.example.com/shop",
    "postgres://reader:12'hunter@db.example.com/shop",
    "postgres://reader:hunter%2@db.example.com/shop",
    "postgres://reader:hunter@db.example.com:port/shop",
    "postgres://reader:hunter@db.example.com:99999/shop",
    "postgres://reader:hunter@a,b/shop",
    "postgres://reader:hunter@/shop",
    "postgres://db.example.com/shop?user=reader&password=abc hunter",
    "postgres://db.example.com/shop?user=reader&password=abc'hunter",
    "host=db.example.com user=reader password=hunter",
    "reader:hunter/2@db.example.com/shop",
    "mysql://reader:hunter@db.example.com/shop",
    "hunter",
  ])("is refused without repeating %s", (text) => {
    const read = readAddress(text);
    expect(read).toHaveProperty("problem");
    expect(JSON.stringify(read)).not.toMatch(/hunter/);
  });

  it("is recognised whatever its kind, and other texts are not", () => {
    for (const text of [
      "postgres://db",
      "postgresql+asyncpg://u:p@db/x",
      "mysql://u:p@db/x",
      "host=db password=x",
      "x postgres://u:p@db",
      "app:s3cret@db.internal:5432/shop",
      "app:s3cret@db",
      "app:p@ss@db",
      "psql app:s3cret@db",
    ]) {
      expect(looksLikeAddress(text)).toBe(true);
    }
    for (const text of [
      "db.example.com",
      "Shop: EU @ night",
      "Shop:EU",
      "night@shop.example.com",
      "db:5432",
      "2001:db8::1",
      "https://db.example.com",
    ]) {
      expect(looksLikeAddress(text)).toBe(false);
    }
  });
});
