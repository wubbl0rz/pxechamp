<script>
	// The host of the theme Weeb: Flocke stands on the first card and says something that fits. Loaded by the
	// layout only with this theme. The other places (empty lists, toasts) are in weeb.css.
	import { page } from '$app/state';
	import { installStates } from '#lib/format.js';
	import { data, needsLogin, needsSetup } from '#lib/store.svelte.js';
	import { say } from './sayings.js';
	import pixie from './pixie.webp';
	import style from './weeb.css?url'; // a plain import would load it with every theme

	let styled = $state(false);

	const path = $derived(page.url.pathname);
	const mac = $derived(path.match(/^\/clients\/([^/]+)/)?.[1].toLowerCase());
	const recent = (at, minutes) => Date.now() - Date.parse(at) < minutes * 60_000;

	// who comes, and for what
	const scene = $derived.by(() => {
		if (needsSetup()) return 'pixie setup';
		if (needsLogin()) return 'pixie login';
		if (page.status >= 400) return 'pani lost';
		if (mac && data.loaded) {
			const c = data.clients.find((x) => x.mac === mac || x.macs.includes(mac));
			if (!c) return 'pani lost';
			if (c.install?.state === 'failed' || ['broken', 'skipped'].includes(c.last?.result)) return 'pani oops';
			if (c.install?.state === 'done') return 'patch installed';
			if (installStates[c.install?.state]) return 'pixie installing';
			if (c.last?.result === 'loading') return 'pixie booting';
			return recent(c.last_seen, 24 * 60) ? 'patch hello' : 'susu asleep';
		}
		if (path.startsWith('/images')) return 'patch images';
		if (path.startsWith('/install')) return data.clients.some((c) => installStates[c.install?.state]) ? 'pixie installing' : 'pixie install';
		if (path.startsWith('/settings')) return 'patch settings';
		if (path.startsWith('/docs')) return 'pixie docs';
		if (data.loaded && !data.clients.length) return 'pixie empty'; // Susu sleeps in the list
		return data.clients.some((c) => c.last?.result === 'loading' && recent(c.last.at, 10)) ? 'pixie booting' : 'pixie hello';
	});
	const what = $derived(scene.split(' ')[1]);

	const petals = Array.from({ length: 14 }, (_, i) => ({ left: (i * 37 + 5) % 100, wait: (i * 1.7) % 9, time: 8 + ((i * 3) % 5) }));
	let falling = $state(true);

	let hearts = $state([]), count = 0;
	function click(ev) {
		// not where the keyboard and the mouse belong to a machine
		if (!ev.isPrimary || ev.target.closest?.('canvas, textarea, .xterm') || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		hearts.push({ id: count++, x: ev.clientX, y: ev.clientY, sign: '♥✦♡'[count % 3] });
	}

	$effect(() => {
		const root = document.documentElement.style;
		root.setProperty('--weeb-done', JSON.stringify(say('done')));
		const timer = setTimeout(() => (falling = false), 24_000);
		return () => (root.removeProperty('--weeb-done'), clearTimeout(timer));
	});
</script>

<svelte:head><link rel="stylesheet" href={style} onload={() => (styled = true)} /></svelte:head>
<svelte:window onpointerdown={click} />

{#if styled}
	{#key scene}
		<div class="weeb weeb-host" aria-hidden="true">
			<img src={pixie} alt="" />
			<p>{say(what)}</p>
		</div>
	{/key}
	<div class="weeb weeb-sky" aria-hidden="true">
		{#if falling}
			{#each petals as p (p.left)}<i style:left="{p.left}%" style:animation-delay="{p.wait}s" style:animation-duration="{p.time}s"></i>{/each}
		{/if}
		{#each hearts as h (h.id)}
			<b style:left="{h.x}px" style:top="{h.y}px" onanimationend={() => (hearts = hearts.filter((o) => o !== h))}>{h.sign}</b>
		{/each}
	</div>
{/if}
