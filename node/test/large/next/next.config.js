export default {
  // Next.js must not put them into its bundles, because they start a worker from a file beside their own.
  serverExternalPackages: ["@plotgres/core"],
  // Plotgres has addresses that end with a slash.
  skipTrailingSlashRedirect: true,
};
