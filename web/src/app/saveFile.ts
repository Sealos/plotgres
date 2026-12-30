/** Lets the browser save a file, as a download does. */
export function saveFile(file: Blob, name: string) {
  const address = URL.createObjectURL(file);
  const link = document.createElement("a");
  link.href = address;
  link.download = name;
  link.click();
  // Some browsers read it a little later.
  window.setTimeout(() => {
    URL.revokeObjectURL(address);
  }, 60_000);
}
