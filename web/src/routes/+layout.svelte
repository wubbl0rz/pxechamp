<script>
	import './layout.css';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { ModeWatcher, theme } from 'mode-watcher';
	import { Toaster } from '#lib/components/ui/sonner/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import Commands from '#lib/Commands.svelte';
	import AddWindows from '#lib/AddWindows.svelte';
	import Logo from '#lib/Logo.svelte';
	import Login from '#lib/Login.svelte';
	import Setup from '#lib/Setup.svelte';
	import { peek } from '#lib/prefs.svelte.js';
	import { data, run, needsLogin, needsSetup } from '#lib/store.svelte.js';
	import BookTextIcon from '@lucide/svelte/icons/book-text';
	import DiscIcon from '@lucide/svelte/icons/disc-3';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import SearchIcon from '@lucide/svelte/icons/search';
	import SettingsIcon from '@lucide/svelte/icons/settings';
	import ZapIcon from '@lucide/svelte/icons/zap';

	let { children } = $props();
	const docs = $derived(page.url.pathname.startsWith('/docs'));
	const settings = $derived(page.url.pathname.startsWith('/settings'));
	const settingsTitle = $derived(data.upgrade ? `Settings, PXEChamp ${data.upgrade.version} is out` : 'Settings');

	let commands = $state(false);
	const keys = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ K' : 'Ctrl K';
	function onkeydown(ev) {
		// the screen and the console of a machine have taken it already
		if (ev.defaultPrevented || !(ev.ctrlKey || ev.metaKey) || ev.shiftKey || ev.altKey || ev.key.toLowerCase() !== 'k') return;
		if (!commands && document.querySelector('[role=dialog], [role=alertdialog]')) return; // a question comes first
		ev.preventDefault();
		commands = !commands;
	}

	// the main pages as links next to the logo, docs and settings as buttons on the right
	const mainPages = $derived([
		{ href: '/', label: 'Machines', icon: MonitorIcon, active: (p) => p === '/' || p.startsWith('/clients/') },
		{ href: '/images', label: 'Images', icon: DiscIcon, active: (p) => p.startsWith('/images') },
		...(data.about?.build.slim ? [] : [{ href: '/install', label: 'Quick', title: 'Quick install', icon: ZapIcon, active: (p) => p.startsWith('/install') }])
	]);

	const extras = {
		cats: () => import('#lib/cats/Cats.svelte'),
		weeb: () => import('#lib/weeb/Weeb.svelte'),
		win98: () => import('#lib/win98/Win98.svelte')
	};

	// a theme of the user, a file on the server
	const ownTheme = $derived.by(() => {
		const own = data.themes.find((t) => `custom/${t.name}` === (peek.theme ?? theme.current));
		return own && `/api/themes/${encodeURIComponent(own.name)}?v=${own.version}`;
	});

	// the link of the server log, /#setup=1234-5678: its code leaves the address bar and the history at once
	let setupCode = $state('');
	function takeCode() {
		const code = location.hash.match(/^#setup=(.*)$/)?.[1];
		if (code === undefined) return;
		history.replaceState(history.state, '', location.pathname + location.search);
		setupCode = code;
	}

	onMount(() => {
		takeCode();
		run(async () => {});
	});
</script>

<!-- the link in a tab that is open already loads nothing anew -->
<svelte:window onhashchange={takeCode} onkeydown={(ev) => data.auth?.authenticated && onkeydown(ev)} />

<svelte:head>{#if ownTheme}<link rel="stylesheet" href={ownTheme} />{/if}</svelte:head>

<!-- what a theme has besides its colors, loaded only with it -->
{#snippet friends()}
	{#each new Set([theme.current, peek.theme].filter((t) => extras[t])) as t (t)}
		{#await extras[t]() then { default: Extra }}<Extra />{/await}
	{/each}
{/snippet}

<ModeWatcher />
<Toaster />

<Tooltip.Provider>
	{#if needsSetup()}
		<main class="p-6">{#key setupCode}<Setup link={setupCode}>{@render friends()}</Setup>{/key}</main>
	{:else if needsLogin()}
		<main class="p-6"><Login>{@render friends()}</Login></main>
	{:else if data.auth}
		<Commands bind:open={commands} />
		<!-- the same width on every page, so the header stays put -->
		<main class="mx-auto flex max-w-5xl flex-col gap-6 p-6">
			<header class="flex items-center justify-between gap-2">
				<div class="flex items-center gap-4 sm:gap-6">
					<h1 class="flex items-center gap-3 text-xl font-semibold sm:text-2xl">
						<a href="/" class="flex items-center gap-3">
							<Logo /> <span class="max-[400px]:sr-only">PXEChamp</span>
						</a>
						{#if data.about?.build.dev}
							<!-- dev build (-tags dev): so it's not mistaken for the real one, and the way to the
							     dev page. In the logo's gold (Logo.svelte), amber text is unreadable on light themes -->
							<a href="/dev" title="Dev build, for testing only: test data and tools" class="flex">
								<Badge class="border-transparent bg-[#e8b020] text-[#1a1408]">DEV</Badge>
							</a>
						{/if}
					</h1>
					<!-- plain links, not buttons: they're the site's pages. Narrow screens: icons only -->
					<nav class="flex items-center gap-1 sm:gap-4">
						{#each mainPages as m (m.href)}
							{@const active = m.active(page.url.pathname)}
							<a
								href={m.href}
								title={m.title ?? m.label}
								aria-current={active ? 'page' : undefined}
								class="flex items-center gap-1.5 text-sm font-medium transition-colors max-sm:p-2 [&_svg]:size-4
									{active ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'}"
							>
								<m.icon /> <span class="max-sm:sr-only">{m.label}</span>
							</a>
						{/each}
					</nav>
				</div>
				<div class="flex gap-2">
					<!-- not a field: nobody types in it -->
					<Button variant="outline" size="icon" title="Search ({keys})" aria-label="Search" class="md:text-muted-foreground md:w-auto md:px-2.5 md:text-xs" onclick={() => (commands = true)}>
						<SearchIcon class="md:hidden" /> <span class="max-md:hidden">{keys}</span>
					</Button>
					<Button
						variant={docs ? 'secondary' : 'ghost'}
						href="/docs"
						title="Docs"
						aria-current={docs ? 'page' : undefined}
						class="max-sm:size-8 max-sm:px-0"
					>
						<BookTextIcon /> <span class="max-sm:sr-only">Docs</span>
					</Button>
					<Button
						variant={settings ? 'secondary' : 'outline'}
						size="icon"
						href="/settings"
						title={settingsTitle}
						aria-label={settingsTitle}
						aria-current={settings ? 'page' : undefined}
						class="relative"
					>
						<SettingsIcon />
						{#if data.upgrade}<span class="bg-primary absolute top-0.5 right-0.5 size-2 rounded-full"></span>{/if}
					</Button>
				</div>
			</header>

			{@render friends()}
			{@render children()}
		</main>
		<AddWindows />
	{/if}
</Tooltip.Provider>
