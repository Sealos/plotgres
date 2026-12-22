import icon from "../../../web/public/icon.svg?raw";

/** The icon of the app, so that there is one drawing. */
export const GET = () => new Response(icon, { headers: { "Content-Type": "image/svg+xml" } });
