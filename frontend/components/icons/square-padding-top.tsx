import { createLucideIcon } from "lucide-react";

// `square-padding-top` was added to Lucide after lucide-react 0.454.0.
// Keep the definition local so the icon matches the rest of the set without
// forcing a whole-library upgrade.
export const SquarePaddingTop = createLucideIcon("SquarePaddingTop", [
	["rect", { x: "3", y: "3", width: "18", height: "18", rx: "2", key: "square-padding-top-rect" }],
	["path", { d: "M8 7h8", key: "square-padding-top-inner" }],
]);
