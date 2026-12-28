import { useLayoutEffect, useRef, useState } from "react";

const duration = 240;
const easing = "cubic-bezier(0.3, 0, 0.7, 1)";

// The extra right margin is negative during motion so the row can slide
// without changing the dashboard's layout on every frame.
function animateSidebar(sidebar: HTMLElement, row: HTMLElement, expanding: boolean) {
	const distance = -parseFloat(getComputedStyle(row).marginRight);
	const header = sidebar.querySelector<HTMLElement>("[data-sidebar-brand]")!;
	const nav = sidebar.querySelector("nav")!;
	const icon = nav.querySelector('[data-nav-level="top"] > svg')?.getBoundingClientRect();
	const center = (sidebar.clientWidth - distance) / 2;
	const shift = icon ? center - (icon.left - nav.getBoundingClientRect().left + icon.width / 2) : 0;
	const headerHeight = header.offsetHeight;
	const footer = sidebar.querySelector("[data-sidebar-footer]")!;
	const submenu = nav.querySelector<HTMLElement>('[data-sidebar-submenu][aria-hidden="false"]');
	const submenuHeight = submenu?.offsetHeight ?? 0;
	const animations: Animation[] = [];
	function animate(element: Element, frames: Keyframe[], curve = easing) {
		const effect = new KeyframeEffect(element, expanding ? frames.reverse() : frames, {
			duration, easing: curve, fill: "both",
		});
		const animation = new Animation(effect, document.timeline);
		animation.currentTime = 0;
		animations.push(animation);
	}

	animate(row, [
		{ transform: "translate3d(0,0,0)" },
		{ transform: `translate3d(-${distance}px,0,0)` },
	]);

	// Lay out responsive charts once at their destination width. Interpolate
	// the grid from its previous bounds, keeping its labels at natural size.
	const dashboard = row.querySelector<HTMLElement>("[data-dashboard-grid]");
	if (dashboard && dashboard.offsetWidth) {
		const ratio = 1 + (expanding ? distance : -distance) / dashboard.offsetWidth;
		function fit(element: Element, scale: number) {
			const initial = { transform: `scaleX(${scale})`, transformOrigin: "left center" };
			const final = { transform: "scaleX(1)", transformOrigin: "left center" };
			animate(element, expanding ? [final, initial] : [initial, final]);
		}
		fit(dashboard, ratio);
		for (const label of dashboard.querySelectorAll("[data-dashboard-label], [data-dashboard-metrics] > * > *")) {
			fit(label, 1 / ratio);
		}
	}

	// The sidebar's overflow clips the contents. Counter-translate the inner
	// layers so the edge slides away while the icons stay at the left.
	for (const child of [footer, header]) {
		animate(child, [{ transform: "translate3d(0,0,0)" }, { transform: `translate3d(${distance}px,0,0)` }]);
	}
	animate(nav, [
		{ transform: `translate3d(0,${headerHeight}px,0)` },
		{ transform: `translate3d(${distance + shift}px,0,0)` },
	]);
	for (const label of sidebar.querySelectorAll("[data-sidebar-fade]")) {
		animate(label, [{ opacity: 1 }, { opacity: 0, offset: expanding ? 0.73 : 0.27 }, { opacity: 0 }], "linear");
	}
	// Close the space below an open menu without resizing its grid every frame.
	if (submenuHeight) {
		for (let row = submenu?.parentElement?.nextElementSibling; row; row = row.nextElementSibling) {
			animate(row, [{ transform: "translateY(0)" }, { transform: `translateY(-${submenuHeight}px)` }]);
		}
	}
	const avatar = sidebar.querySelector("[data-sidebar-footer] [data-slot=avatar]");
	if (avatar) {
		animate(avatar, [
			{ transform: "translateY(0) scale(1)" },
			{ transform: "translateY(2px) scale(1.125)" },
		]);
	}
	return animations;
}

export function useDesktopSidebarMotion(enabled: boolean) {
	const sidebarRef = useRef<HTMLElement>(null);
	const rowRef = useRef<HTMLDivElement>(null);
	const animations = useRef<Animation[]>([]);
	const pending = useRef(false);
	const [expanding, setExpanding] = useState(false);
	const [moving, setMoving] = useState(false);

	function prepareToggle(collapsed: boolean) {
		if (pending.current) {
			setMoving(false);
			return;
		}
		if (animations.current.length) {
			for (const animation of animations.current) animation.reverse();
			return;
		}
		if (!enabled || typeof KeyframeEffect === "undefined" || typeof Animation === "undefined" || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
		setExpanding(collapsed);
		setMoving(true);
	}

	useLayoutEffect(() => {
		if (!moving) return;
		if (!enabled || !sidebarRef.current || !rowRef.current) {
			setMoving(false);
			return;
		}
		const sidebar = sidebarRef.current;
		const row = rowRef.current;
		// WebKit can spend the first paint resizing the dashboard's charts.
		// Commit the initial geometry before the animation clock starts.
		pending.current = true;
		const group = animateSidebar(sidebar, row, expanding);
		animations.current = group;
		let frame = requestAnimationFrame(() => {
			frame = requestAnimationFrame(() => {
				pending.current = false;
				for (const animation of group) animation.play();
			});
		});
		group[0].onfinish = () => setMoving(false);
		return () => {
			cancelAnimationFrame(frame);
			pending.current = false;
			group[0].onfinish = null;
			for (const animation of group) animation.cancel();
			animations.current = [];
		};
	}, [enabled, expanding, moving]);

	return { sidebarRef, rowRef, moving, expanding, prepareToggle };
}
