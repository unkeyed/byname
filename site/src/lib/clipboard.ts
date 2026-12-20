// Shared by the install commands and code samples in articles and guides.
export async function copy(source: HTMLElement) {
  const value = source.textContent ?? "";
  try {
    await navigator.clipboard.writeText(value);
  } catch {
    // Self-hosted HTTP sites may have no Clipboard API. Fall back to
    // selectable text, and leave it selected if automatic copy fails.
    const details = source.closest("details");
    const wasOpen = details?.open;
    if (details) details.open = true;
    const range = document.createRange();
    range.selectNodeContents(source);
    const selection = getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    try {
      if (document.execCommand("copy")) {
        selection?.removeAllRanges();
        if (details && !wasOpen) details.open = false;
        return true;
      }
    } catch {
      // The visitor can still copy the original selection.
    }
    source.scrollIntoView({ block: "nearest" });
    return false;
  }
  return true;
}

let dismiss: number;

export function showToast(message: string) {
  const toast = document.querySelector<HTMLElement>(".toast")!;
  toast.textContent = message;
  toast.classList.add("show");
  clearTimeout(dismiss);
  dismiss = window.setTimeout(() => toast.classList.remove("show"), 3600);
}
