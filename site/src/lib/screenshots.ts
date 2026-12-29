// The reports also appear in the README and in the blog.
const images = import.meta.glob<ImageMetadata>(
  ["../../../docs/images/*.webp", "../assets/tour/*.webp"],
  { eager: true, import: "default" },
);

type Report = "this-week" | "missed" | "handled";
type Tour = "questions" | "traffic" | "changes" | "crawlers" | "social";

export function screenshots(name: Report | Tour) {
  const root = ["this-week", "missed", "handled"].includes(name) ? "../../../docs/images" : "../assets/tour";
  const image = (suffix = "") => images[`${root}/${name}${suffix}.webp`];
  return { wide: image(), phone: image("-phone"), dark: image("-dark"), phoneDark: image("-phone-dark") };
}
