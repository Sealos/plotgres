import { plotgres } from "@plotgres/next";

export const dynamic = "force-dynamic";
export const { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } = plotgres({
  // Next.js has no address of the client. This is only for the test: the header can come from anybody.
  clientAddress: (request) =>
    process.env.ADDRESS_HEADER ? (request.headers.get(process.env.ADDRESS_HEADER) ?? undefined) : undefined,
});
