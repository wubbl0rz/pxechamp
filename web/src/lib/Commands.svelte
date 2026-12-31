<script>
	// The command menu, Ctrl+K: to a page, a card on it, a machine, an image or a setting, and what one does often. Nothing in here
	// erases anything or restarts a machine. All of it is there at once, in short; what has many rows comes with the search.
	import { tick, untrack } from 'svelte';
	import { setMode, setTheme, theme } from 'mode-watcher';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.js';
	import { cut } from '#lib/commands.js';
	import { addISOs, addLink } from '#lib/isos.svelte.js';
	import { bytes, clientName, connected, matches, sortClients } from '#lib/format.js';
	import { versionText } from '#lib/image.js';
	import { allThemes, prefs, showTheme } from '#lib/prefs.svelte.js';
	import { addImage, data, run } from '#lib/store.svelte.js';
	import { choices, chosen, setNext } from '#lib/NextBoot.svelte';
	import AddImage from '#lib/AddImage.svelte';
	import AddMachine from '#lib/AddMachine.svelte';
	import EntryIcon from '#lib/EntryIcon.svelte';
	import ThemeSwatch from '#lib/ThemeSwatch.svelte';
	import * as Command from '#lib/components/ui/command/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
	import BookOpenIcon from '@lucide/svelte/icons/book-open';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import PaletteIcon from '@lucide/svelte/icons/palette';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import PowerIcon from '@lucide/svelte/icons/power';
	import SettingsIcon from '@lucide/svelte/icons/settings';
	import TerminalIcon from '@lucide/svelte/icons/square-terminal';

	let { open = $bindable(false) } = $props();
	let search = $state(''), step = $state.raw(null); // step: a second list, { title, items }, up: the one before it
	let went = false; // to another page or box, which gets the keyboard
	let adding = $state(''); // the box of an action

	const pages = { Machines: '/', Images: '/images', 'Quick install': '/install', Windows: '/images/windows', Settings: '/settings', Docs: '/docs', API: '/docs?tab=api', Tokens: '/docs?tab=tokens' };
	// with the search: more pages, and the cards of a page by their titles. TestCommands compares all with the pages
	const morePages = { Hardware: '/images/hardware', 'UEFI Shell': '/images/uefi-shell', FreeDOS: '/images/freedos-files' };
	const cards = {
		'Quick install': ['Systems', 'Defaults', 'SSH keys', 'Post-install scripts'],
		Windows: ['Unattended', 'Defaults', 'Windows 11 without TPM 2.0', 'Drivers', 'Your own answer files'],
		Settings: ['Browser', 'Server', 'Logs', 'Splash pictures', 'About'],
		Tokens: ['API tokens']
	};
	// the settings, each with its id there
	const settings = { 'Date & time': 'region', 'Update time': 'update-time', 'Menu timeout': 'menu-timeout', Interface: 'interface', 'Automatic scan': 'automatic-scan', 'Scan interval': 'scan-every',
		'Address of the web UI': 'web-address', 'Screen of Linux and Windows Setup': 'linux-screen', 'Secure Boot': 'secure-boot', 'Secure Boot key': 'secure-boot-key', 'Windows share port': 'windows-port',
		'Keep logs for': 'keep-logs', 'Server log': 'server-log', Password: 'current', 'Look for new versions of PXEChamp': 'look-for-releases',
		'Zero touch': 'zero-touch', 'Plans end after': 'zero-touch-hours' };

	// a slim build has no page for these, and no image for some of the others (slim.go)
	const there = (name) => !data.about?.build.slim || !['Windows', 'Quick install', 'FreeDOS', 'Windows share port', 'Zero touch', 'Plans end after'].includes(name);
	const shown = (list) => Object.entries(list).filter(([name]) => there(name));

	// find: what to go to there. The page draws it when it has its data, and may still grow above it
	async function go(href, find, block) {
		went = true;
		await goto(href);
		for (let i = 0; find && !find() && i < 40; i++) await new Promise((r) => setTimeout(r, 50));
		const el = find?.();
		if (!el) return;
		el.focus({ preventScroll: true });
		el.scrollIntoView({ block });
		const grows = new ResizeObserver(() => el.scrollIntoView({ block }));
		grows.observe(document.querySelector('main'));
		const stop = new AbortController(), own = () => (grows.disconnect(), stop.abort());
		for (const act of ['wheel', 'pointerdown', 'keydown']) addEventListener(act, own, { signal: stop.signal });
		setTimeout(own, 2000);
	}
	const goSetting = (id) => go(pages.Settings, () => document.getElementById(id), 'center');
	const goCard = (page, title) =>
		go(pages[page], () => {
			const el = [...document.querySelectorAll('main :is([data-slot=card-title], h2)')].find((t) => t.textContent.trim() === title);
			if (el) (el.tabIndex = -1), (el.style.cssText = 'outline: none; scroll-margin-top: 5rem'); // Tab goes on from here
			return el;
		}, 'start');
	// the guide, only the titles and headings of its pages (web/guide.js)
	const guide = Object.entries(import.meta.glob('../../../guide/*.md', { eager: true, query: '?headings', import: 'default' })).flatMap(([file, headings]) => {
		const href = `/docs/${file.match(/([^/]+)\.md$/)[1]}`.replace('/README', '');
		return headings.map(({ id, text }, n) => ({ id: `${href}#${id}`, label: text, more: n ? headings[0].text : 'Guide', tags: ['guide', 'docs'], Icon: BookOpenIcon, run: () => go(n ? `${href}#${id}` : href) }));
	});
	const nextBoots = (c) => ({
		title: `Next boot of ${clientName(c)}`,
		items: () => choices(c).map((t) => ({ id: t.value, label: t.variant ? `${t.label} · ${t.variant}` : t.label, more: t.category, tags: t.tags, on: t.value === chosen(c), run: () => setNext(c, t.value) }))
	});
	const themeStep = {
		title: 'Theme',
		items: () => allThemes(data.themes).map((t) => ({ id: t.value, label: t.label, theme: t, on: t.value === (theme.current || 'default'), run: () => setTheme(t.value === 'default' ? '' : t.value) }))
	};

	// what was picked last, by its key: what is gone is left out
	const RECENT = 'pxechamp-recent';
	const picked = () => JSON.parse(localStorage.getItem(RECENT) ?? '[]');
	// as in the list of machines, but in the order from when this was opened: nothing moves while somebody picks
	let opened = { order: new Map(), recent: [] };
	const { order, recent } = $derived(!open ? opened : (opened = untrack(() => ({
		order: new Map(sortClients(data.clients, prefs.sort).map((c, n) => [c.mac, n])),
		recent: picked()
	}))));
	const place = (c) => order.get(c.mac) ?? order.size;
	const machines = $derived(data.clients.toSorted((a, b) => place(a) - place(b)));
	// what one does with a machine: a row for each, or one for all that opens their list
	const each = $derived([
		{ label: 'Next boot', Icon: ArrowRightIcon, items: machines.map((c) => ({ id: `next ${c.mac}`, label: `Next boot of ${clientName(c)}`, more: c.next?.label, tags: [c.mac, c.ip], Icon: ArrowRightIcon, then: nextBoots(c) })) },
		{ label: 'Wake up', Icon: PowerIcon, items: machines.filter((c) => !connected(c)).map((c) => ({ id: `wake ${c.mac}`, label: `Wake up ${clientName(c)}`, tags: [c.mac, c.ip], Icon: PowerIcon, run: () => run(() => api.post(`/v1/machines/${c.mac}/wake`), `Waking up ${clientName(c)}`) })) },
		{ label: 'Console', Icon: TerminalIcon, items: machines.filter((c) => c.awaits?.here && !c.awaits.windows).map((c) => ({ id: `console ${c.mac}`, label: `Console of ${clientName(c)}`, tags: [c.mac, c.ip], Icon: TerminalIcon, run: () => go(`/clients/${c.mac}?tab=console`) })) }
	]);
	// label, more: on the right, also for the search. run: what it does, then: the list that it opens. id: where the label is not the only one
	const all = $derived.by(() => {
		const page = (label, href, more) => ({ label, more, Icon: ArrowRightIcon, run: () => go(href) });
		const [added, others] = [true, false].map((on) => data.entries.filter((e) => !!e.enabled === on && !Object.values(morePages).includes(`/images/${e.id}`)));
		return {
			Machines: machines.map((c) => ({ id: c.mac, label: clientName(c), more: c.ip, tags: [c.mac, c.hostname, c.model], Icon: MonitorIcon, run: () => go(`/clients/${c.mac}`) })),
			Actions: [
				...each.flatMap((a) => a.items),
				...['Add machine', 'Add image'].map((label) => ({ label, Icon: PlusIcon, run: () => ((went = true), (adding = label)) }))
			],
			Pages: [
				...shown(pages).map(([label, href]) => page(label, href)),
				...shown(morePages).map(([label, href]) => page(label, href, 'Images')),
				...shown(cards).flatMap(([on, titles]) => titles.map((label) => ({ id: `${on} ${label}`, label, more: on, typed: true, Icon: ArrowRightIcon, run: () => goCard(on, label) })))
			],
			Images: [
				...added.map((e) => ({ id: e.id, label: e.name, more: versionText(e), tags: [e.category, ...(e.tags ?? [])], entry: e, run: () => go(`/images/${e.id}`) })),
				...others.map((e) => ({ id: `add ${e.id}`, label: `Add ${e.name}`, more: e.download_size && bytes(e.download_size), tags: [e.category, e.id, ...(e.tags ?? [])], typed: true, entry: e, run: () => ((went = !!e.languages), addImage(e)) }))
			],
			Settings: [
				{ label: 'Theme', Icon: PaletteIcon, then: themeStep },
				...['System', 'Light', 'Dark'].map((m) => ({ label: `Mode: ${m}`, Icon: PaletteIcon, run: () => setMode(m.toLowerCase()) })),
				...shown(settings).map(([label, id]) => ({ label, Icon: SettingsIcon, run: () => goSetting(id) }))
			],
			Guide: guide.map((i) => ({ ...i, typed: true }))
		};
	});
	const hits = $derived.by(() => {
		let groups;
		if (step) groups = { [step.title]: step.items() };
		else if (search.trim()) groups = all;
		else {
			const every = Object.values(all).flat(), last = recent.map((k) => every.find((i) => key(i) === k)).filter(Boolean).slice(0, 3);
			const rest = (items) => items.filter((i) => !i.typed && !last.includes(i));
			const one = each.filter((a) => a.items.length).map((a) => ({ label: a.label, id: `all ${a.label}`, Icon: a.Icon, then: { title: a.label, items: () => each.find((x) => x.label === a.label).items } }));
			groups = { Recent: last, ...all, Actions: [...one, ...all.Actions.slice(-2)] };
			for (const g in groups) if (g !== 'Recent') groups[g] = rest(groups[g]);
		}
		const most = { Machines: !step && !search.trim() ? 5 : undefined, Guide: 3 };
		return Object.entries(groups).map(([heading, items]) => ({ heading, items: items.filter((i) => matches(search, i.label, i.more, i.tags)), most: most[heading] }));
	});
	// a row costs some milliseconds: the first ones, and more while one scrolls
	const ROWS = 30;
	let rows = $state(ROWS);
	const found = $derived(cut(hits, rows));

	function pick(item) {
		if (Object.values(all).flat().includes(item)) { // none of a second list
			localStorage.setItem(RECENT, JSON.stringify([key(item), ...picked().filter((k) => k !== key(item))].slice(0, 10)));
		}
		if (item.then) return (search = ''), (step = { ...item.then, up: step });
		open = false;
		item.run();
	}
	const back = () => ((step = step.up), (search = ''));
	// before the component, which has Home and End for the list: they are of the text, with Ctrl of the list
	function keydown(ev) {
		if (['Home', 'End'].includes(ev.key) && !ev.ctrlKey) return ev.stopPropagation();
		if (step && !search && ev.key === 'Backspace') return ev.preventDefault(), back();
		const way = { PageDown: 1, PageUp: -1 }[ev.key];
		if (!way) return;
		ev.preventDefault();
		const items = [...list.querySelectorAll('[data-slot=command-item]')], from = items.findIndex((i) => i.dataset.value === at);
		if (from < 0) return;
		const far = (i) => Math.abs(i.offsetTop - items[from].offsetTop) <= list.clientHeight - i.offsetHeight;
		let to = from;
		while (items[to + way] && far(items[to + way])) to += way;
		at = items[to].dataset.value;
		list.scrollTop += items[to].getBoundingClientRect().top - items[from].getBoundingClientRect().top;
		items[to].scrollIntoView({ block: 'nearest' });
	}
	const key = (i) => i.id ?? i.label;
	let list = $state(null), at = $state('');
	$effect(() => {
		search, step;
		if (!open) return;
		const on = search ? -1 : untrack(() => hits[0]?.items.findIndex((i) => i.on) ?? -1); // a second list begins at what is chosen now
		rows = Math.max(ROWS, on + ROWS / 2);
		tick().then(async () => {
			if (list) list.scrollTop = 0;
			at = found.length ? key(found[0].items[Math.max(0, on)]) : '';
			await tick();
			list?.querySelector('[data-selected]')?.scrollIntoView({ block: 'nearest' });
		});
	});
	// the themes show while one goes through them, as in the settings
	const themes = $derived(open && step?.title === themeStep.title);
	$effect(() => {
		if (themes) showTheme(found[0]?.items.find((i) => key(i) === at)?.id);
	});
	$effect(() => themes && (() => showTheme()));
	// ready for the next time
	$effect(() => {
		if (open) (search = ''), (step = null), (went = false);
	});
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		showCloseButton={false}
		class="top-4 translate-y-0 overflow-hidden rounded-xl! p-0 sm:top-[15vh] sm:max-w-lg"
		onCloseAutoFocus={(ev) => went && ev.preventDefault()}
		onEscapeKeydown={(ev) => step && (ev.preventDefault(), back())}
	>
		<Dialog.Title class="sr-only">Commands</Dialog.Title>
		<!-- its vim keys have Ctrl+K, too -->
		<Command.Root bind:value={at} shouldFilter={false} vimBindings={false} label="Commands">
			<Command.Input bind:value={search} onkeydown={keydown} placeholder={step ? step.title : 'Page, machine, image or setting'} />
			<Command.List bind:ref={list} class="max-h-[50dvh]" onscroll={() => list.scrollHeight - list.scrollTop < 2 * list.clientHeight && rows < hits.reduce((n, g) => n + Math.min(g.items.length, g.most ?? Infinity), 0) && (rows += ROWS)}>
				{#if !found.length}<p class="py-6 text-center text-sm" role="status">Nothing found.</p>{/if}
				{#each found as g (g.heading)}
					<Command.Group heading={g.heading}>
						{#each g.items as i (key(i))}
							<Command.Item value={key(i)} data-checked={!!i.on} class="phone:min-h-11" onSelect={() => pick(i)}>
								{#if i.theme}<ThemeSwatch theme={i.theme} />{:else if i.entry}<EntryIcon e={i.entry} />{:else if i.Icon}<i.Icon />{/if}
								<span class="flex-1 truncate">{i.label}{i.then ? ' …' : ''}</span>
								{#if i.more}<span class="text-muted-foreground shrink-0 text-xs">{i.more}</span>{/if}
							</Command.Item>
						{/each}
						{#if g.left && g.heading === 'Machines'}<p class="text-muted-foreground px-2 py-1.5 text-xs">{g.left} more, type to find them.</p>{/if}
					</Command.Group>
				{/each}
			</Command.List>
		</Command.Root>
	</Dialog.Content>
</Dialog.Root>

<!-- on whatever page one is -->
<AddMachine bind:open={() => adding === 'Add machine', (on) => on || (adding = '')} />
<AddImage entries={data.entries.filter((e) => !e.always)} faults={data.plugins} bind:open={() => adding === 'Add image', (on) => on || (adding = '')} onadd={addImage} onfiles={addISOs} onlink={addLink} />
