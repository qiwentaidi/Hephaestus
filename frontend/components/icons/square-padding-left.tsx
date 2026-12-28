import { createLucideIcon } from "lucide-react";

// `square-padding-left` was added to Lucide after lucide-react 0.454.0.
// Keep the definition local so the icon matches the rest of the set without
// forcing a whole-library upgrade.
export const SquarePaddingLeft = createLucideIcon("SquarePaddingLeft", [
	["rect", { x: "3", y: "3", width: "18", height: "18", rx: "2", key: "square-padding-left-rect" }],
	["path", { d: "M7 16V8", key: "square-padding-left-inner" }],
]);
