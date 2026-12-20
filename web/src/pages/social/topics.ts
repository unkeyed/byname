/** Match the server's whitespace and case handling without changing the spelling people typed. */
export function splitTopics(text: string) {
  const seen = new Set<string>();
  return text.split(/[,\n]/).map((t) => t.trim().replace(/\s+/g, " ")).filter((t) => {
    const key = t.toLowerCase();
    if (!t || seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

export function topicError(topics: string[]) {
  if (topics.length > 40) return "Use up to 40 topics.";
  if (topics.some((t) => [...t].length < 2 || [...t].length > 80 || !/[\p{L}\p{N}]/u.test(t))) {
    return "Each topic needs 2 to 80 characters including a letter or number.";
  }
  return "";
}
