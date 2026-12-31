<script>
	import { onDestroy } from 'svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { setMode, setTheme, theme, userPrefersMode } from 'mode-watcher';
	import { toast } from 'svelte-sonner';
	import { api, auth } from '#lib/api.js';
	import { allThemes, prefs, setPref, showTheme, weekStartsOn } from '#lib/prefs.svelte.js';
	import ConfirmDialog from '#lib/ConfirmDialog.svelte';
	import Fold from '#lib/Fold.svelte';
	import ThemeSwatch from '#lib/ThemeSwatch.svelte';
	import Fingerprint from '#lib/Fingerprint.svelte';
	import SystemLog from '#lib/SystemLog.svelte';
	import TimePicker from '#lib/TimePicker.svelte';
	import Upgrade from '#lib/Upgrade.svelte';
	import { focusError, plain, submit } from '#lib/form.js';
	import { bytes, dateTime, formatDay, formatTime } from '#lib/format.js';
	import { data, run } from '#lib/store.svelte.js';
	import ArrowRightIcon from '@lucide/svelte/icons/arrow-right';
	import MonitorIcon from '@lucide/svelte/icons/monitor';
	import SunIcon from '@lucide/svelte/icons/sun';
	import MoonIcon from '@lucide/svelte/icons/moon';
	import LogOutIcon from '@lucide/svelte/icons/log-out';
	import PlusIcon from '@lucide/svelte/icons/plus';
	import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
	import TrashIcon from '@lucide/svelte/icons/trash-2';

	// Browser = only this browser (localStorage: light/dark and the color theme are mode-watcher's,
	// dates and times prefs.svelte.js), Server = for everyone with one Save, Logs and About = saved at once.

	// --- browser ---
	const modes = [
		{ value: 'system', label: 'System', icon: MonitorIcon },
		{ value: 'light', label: 'Light', icon: SunIcon },
		{ value: 'dark', label: 'Dark', icon: MoonIcon }
	];
	// the color theme: a hovered (or arrow-keyed) entry is shown right away, only on <html> and not
	// saved; picking one saves it (mode-watcher), closing without a pick goes back to the saved one
	const themes = $derived(allThemes(data.themes));
	const currentTheme = $derived(theme.current || 'default');
	const themeOf = (value) => themes.find((t) => t.value === value) ?? themes[0];
	// Weeb moves the page: the open list stays where it is, so no other theme gets under the mouse
	let themeButton = $state(null);
	let themeAnchor = $state(null);
	let themesOpen = false; // the list still tells what the mouse is on while it fades out
	function themeList(open) {
		themesOpen = open;
		if (open) {
			const place = themeButton.getBoundingClientRect();
			themeAnchor = { getBoundingClientRect: () => place };
		} else {
			showTheme();
		}
	}
	onDestroy(() => themesOpen && themeList(false)); // the back button leaves the list open
	const regionOptions = [
		{ value: 'auto', label: 'Auto' },
		{ value: 'de', label: 'DE' },
		{ value: 'uk', label: 'UK' },
		{ value: 'us', label: 'US' },
		{ value: 'iso', label: 'ISO' }
	];
	// preview of the chosen region: Nov 15 (day and month can't be mixed up), 14:30
	const example = new Date(2026, 10, 15, 14, 30);
	const preview = $derived.by(() => {
		prefs.region; // re-run on change
		return `${formatDay(example)}, ${formatTime(example)} · week starts ${weekStartsOn() === 0 ? 'Sunday' : 'Monday'}`;
	});

	// --- server: the settings for everyone, one Save ---
	let form = $state(null); // a copy of data.settings while editing; timeout as text
	const saved = $derived(data.settings);
	function fresh() {
		form = { ...saved, menu_timeout: String(saved.menu_timeout), windows_port: String(saved.windows_port), scan_every: String(saved.scan_every), zero_touch_hours: String(saved.zero_touch_hours), interface: saved.interface || 'auto' };
		webError = '';
	}
	$effect(() => {
		if (saved && !form) fresh();
	});
	const timeoutOK = $derived(/^\d+$/.test(form?.menu_timeout ?? '') && Number(form.menu_timeout) <= 3600);
	const portOK = $derived(/^\d+$/.test(form?.windows_port ?? '') && Number(form.windows_port) >= 1 && Number(form.windows_port) <= 65535);
	const everyOK = $derived(/^\d+$/.test(form?.scan_every ?? '') && Number(form.scan_every) >= 30 && Number(form.scan_every) <= 86400);
	const lookOK = $derived(everyOK || !form?.automatic_scan); // off: the number is not in use
	const hoursOK = $derived(/^\d+$/.test(form?.zero_touch_hours ?? '') && Number(form.zero_touch_hours) >= 1 && Number(form.zero_touch_hours) <= 720);
	const plansOK = $derived(hoursOK || !form?.zero_touch);
	const dirty = $derived(
		!!form &&
			!!saved &&
			(form.update_time !== saved.update_time ||
				form.menu_timeout !== String(saved.menu_timeout) ||
				form.windows_port !== String(saved.windows_port) ||
				form.automatic_scan !== saved.automatic_scan ||
				(form.automatic_scan && form.scan_every !== String(saved.scan_every)) ||
				form.secure_boot !== saved.secure_boot ||
				form.linux_screen !== saved.linux_screen ||
				form.zero_touch !== saved.zero_touch ||
				(form.zero_touch && form.zero_touch_hours !== String(saved.zero_touch_hours)) ||
				form.web_address.trim() !== saved.web_address ||
				form.interface !== (saved.interface || 'auto'))
	);
	// the settings outside of the box with the button Save
	let savingNow = $state(false); // never together with the other Save: each sends all settings
	async function saveNow(change) {
		savingNow = true;
		await run(() => api.put('/settings', { ...saved, ...change }));
		savingNow = false;
	}
	const keepTimes = [[7, '7 days'], [30, '30 days'], [90, '90 days'], [0, 'For ever']];
	let deletingLogs = $state(false);
	let looking = $state(false);
	async function look() {
		looking = true;
		if (await run(() => api.post('/upgrade/look'))) {
			if (data.upgrade) scrollTo({ top: 0, behavior: 'smooth' }); // its card
			toast.success(data.upgrade ? `PXEChamp ${data.upgrade.version} is out` : 'You have the newest version');
		}
		looking = false;
	}
	let logOpen = $state(false); // of the server
	const net = $derived(data.about?.server.net);
	let savingServer = $state(false);
	let webError = $state(''); // what the server says about the address of the web UI
	async function saveServer(e) {
		e.preventDefault();
		savingServer = true;
		const body = { ...form, keep_logs: saved.keep_logs, look_for_releases: saved.look_for_releases, windows_no_tpm: saved.windows_no_tpm, menu_timeout: Number(form.menu_timeout), windows_port: Number(form.windows_port), scan_every: everyOK ? Number(form.scan_every) : saved.scan_every, zero_touch_hours: hoursOK ? Number(form.zero_touch_hours) : saved.zero_touch_hours, interface: form.interface === 'auto' ? '' : form.interface };
		const errors = await submit(() => api.put('/settings', body));
		webError = errors?.web_address ?? '';
		if (webError) focusError(e.target);
		// saved: a fresh copy of what the server has now; an error keeps the input
		if (!errors && (await run(() => {}, 'Saved'))) fresh();
		savingServer = false;
	}

	// --- splash pictures ---
	let fileInput = $state(null);
	let uploading = $state(false);
	let picture = $state(''); // the one to delete
	let deletingPicture = $state(false);
	// the server refuses to turn off the last one, run() shows why
	const setPicture = (name, on) => run(() => api.put(`/splash/${encodeURIComponent(name)}`, { on }));
	const onlyOn = (name) => data.splash.every((p) => p.on === (p.name === name));
	async function uploadPictures(e) {
		uploading = true;
		for (const f of e.target.files) await run(() => api.upload('/splash', f), `${f.name} added`);
		e.target.value = '';
		uploading = false;
	}

	// --- password ---
	let pw = $state({ current: '', password: '', again: '' });
	let pwError = $state('');
	let saving = $state(false);
	const pwFilled = $derived(!!(pw.current && pw.password && pw.again));

	async function savePassword(e) {
		e.preventDefault();
		if (pw.password !== pw.again) pwError = 'The new passwords differ';
		if (pwError) return;
		saving = true;
		try {
			await api.put('/password', { current: pw.current, password: pw.password });
			pw = { current: '', password: '', again: '' };
			toast.success('Password changed');
		} catch (err) {
			if (err.status !== 401) pwError = err.message;
		} finally {
			saving = false;
		}
	}

	// this browser's login
	let loggingOut = $state(false);
	async function logout() {
		loggingOut = true;
		try {
			await api.post('/logout');
			auth.onUnauthorized(); // the login shows, the event stream ends
		} catch (err) {
			toast.error(err.message);
		} finally {
			loggingOut = false;
		}
	}

	// --- about this server ---
	const srv = $derived(data.about?.server);
	const build = $derived(data.about?.build);
</script>

<svelte:head><title>Settings · PXEChamp</title></svelte:head>

<!-- one row per setting: title and hint on the left, the control on the right (stacked on
     narrow screens) -->
{#snippet row(id, title, hint, control, error = '', arg = undefined, badge = '')}
	<div class="flex flex-col gap-3 py-4 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
		<div class="grid gap-1">
			<div class="flex items-center">
				{#if id}
					<Label for={id}>{title}</Label>
				{:else}
					<p class="text-sm leading-none font-medium">{title}</p>
				{/if}
				{#if badge}<Badge variant="secondary" class="-my-1 ml-2">{badge}</Badge>{/if}
			</div>
			{#if error || hint}<p class="text-sm {error ? 'text-destructive' : 'text-muted-foreground'}">{error || hint}</p>{/if}
		</div>
		<div class="shrink-0">{@render control(arg)}</div>
	</div>
{/snippet}

{#snippet modeControl()}
	<!-- a click on the selected one would clear it: the setter ignores "", so it stays selected -->
	<ToggleGroup.Root
		type="single"
		variant="outline"
		size="sm"
		bind:value={() => userPrefersMode.current ?? 'system', (v) => v && setMode(v)}
	>
		{#each modes as m (m.value)}
			<ToggleGroup.Item value={m.value} class="px-3 text-xs"><m.icon /> {m.label}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
{/snippet}

{#snippet themeControl()}
	<Select.Root
		type="single"
		value={currentTheme}
		onValueChange={(v) => v && setTheme(v === 'default' ? '' : v)}
		onOpenChange={themeList}
	>
		<Select.Trigger bind:ref={themeButton} size="sm" class="w-40 text-xs" aria-label="Theme">
			{@const t = themeOf(currentTheme)}
			<span class="flex items-center gap-2"><ThemeSwatch theme={t} /> {t.label}</span>
		</Select.Trigger>
		<Select.Content align="end" customAnchor={themeAnchor}>
			{#each themes as t (t.value)}
				<Select.Item value={t.value} label={t.label} class="text-xs" onHighlight={() => themesOpen && showTheme(t.value)}>
					<ThemeSwatch theme={t} />
					{t.label}
				</Select.Item>
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

{#snippet region()}
	<ToggleGroup.Root
		id="region"
		type="single"
		variant="outline"
		size="sm"
		bind:value={() => prefs.region, (v) => v && setPref('region', v)}
	>
		{#each regionOptions as r (r.value)}
			<ToggleGroup.Item value={r.value} class="px-3 text-xs">{r.label}</ToggleGroup.Item>
		{/each}
	</ToggleGroup.Root>
{/snippet}

<Upgrade />

<Card.Root>
	<Card.Header>
		<Card.Title>Browser</Card.Title>
		<Card.Description>Only for this browser.</Card.Description>
	</Card.Header>
	<Card.Content class="divide-y">
		{@render row('', 'Mode', '', modeControl)}
		{@render row('', 'Theme', '', themeControl)}
		{@render row('', 'Date & time', preview, region)}
		{@render row('', 'Signed in', '', logoutButton)}
	</Card.Content>
</Card.Root>

{#snippet pwInput(key)}
	<Input
		id={key}
		type="password"
		revealable
		class="sm:w-56"
		autocomplete={key === 'current' ? 'current-password' : 'new-password'}
		bind:value={pw[key]}
		aria-invalid={!!pwError && key !== 'current'}
	/>
{/snippet}
{#snippet logoutButton()}
	<Button variant="outline" loading={loggingOut} onclick={logout}><LogOutIcon /> Log out</Button>
{/snippet}

{#snippet timeControl()}
	<TimePicker id="update-time" class="w-32" bind:value={form.update_time} />
{/snippet}
{#snippet timeoutControl()}
	<Input id="menu-timeout" inputmode="numeric" class="w-32" bind:value={form.menu_timeout} aria-invalid={!timeoutOK} />
{/snippet}
{#snippet webAddressControl()}
	<Input
		id="web-address"
		type="url"
		class="sm:w-72"
		placeholder={srv.base}
		{...plain}
		bind:value={form.web_address}
		oninput={() => (webError = '')}
		aria-invalid={!!webError}
	/>
{/snippet}
{#snippet portControl()}
	<Input id="windows-port" inputmode="numeric" class="w-32" bind:value={form.windows_port} aria-invalid={!portOK} />
{/snippet}
{#snippet scanControl()}
	<Switch id="automatic-scan" bind:checked={form.automatic_scan} />
{/snippet}
{#snippet scanEveryControl()}
	<!-- in one step: its background would come slower than the rest, and flicker with the switch -->
	<Input id="scan-every" inputmode="numeric" class="w-32 transition-none" disabled={!form.automatic_scan} bind:value={form.scan_every} aria-invalid={!lookOK} />
{/snippet}
{#snippet secureBootControl()}
	<Switch id="secure-boot" bind:checked={form.secure_boot} />
{/snippet}
{#snippet linuxScreenControl()}
	<Switch id="linux-screen" bind:checked={form.linux_screen} />
{/snippet}
{#snippet zeroTouchControl()}
	<Switch id="zero-touch" bind:checked={form.zero_touch} />
{/snippet}
{#snippet planHoursControl()}
	<Input id="zero-touch-hours" inputmode="numeric" class="w-32 transition-none" disabled={!form.zero_touch} bind:value={form.zero_touch_hours} aria-invalid={!plansOK} />
{/snippet}
{#snippet keepLogsControl()}
	<Select.Root type="single" disabled={savingServer} bind:value={() => String(saved.keep_logs), (v) => saveNow({ keep_logs: Number(v) })}>
		<Select.Trigger id="keep-logs" class="w-32">{keepTimes.find(([days]) => days === saved.keep_logs)?.[1]}</Select.Trigger>
		<Select.Content align="end">
			{#each keepTimes as [days, label] (days)}<Select.Item value={String(days)} {label}>{label}</Select.Item>{/each}
		</Select.Content>
	</Select.Root>
{/snippet}
{#snippet deleteLogsControl()}
	<Button variant="outline" onclick={() => (deletingLogs = true)}><TrashIcon /> Delete all logs</Button>
{/snippet}
{#snippet releasesControl()}
	<div class="flex items-center gap-4">
		<Button variant="outline" loading={looking} onclick={look}><RefreshIcon /> Look now</Button>
		<Switch id="look-for-releases" disabled={savingServer} bind:checked={() => saved.look_for_releases, (on) => saveNow({ look_for_releases: on })} />
	</div>
{/snippet}
{#snippet tokensControl()}
	<Button variant="outline" href="/docs?tab=tokens">Manage tokens <ArrowRightIcon /></Button>
{/snippet}
{#snippet secureBootKey()}
	<div id="secure-boot-key"><Fingerprint /></div>
{/snippet}
{#snippet interfaceControl()}
	<Select.Root type="single" bind:value={form.interface}>
		<Select.Trigger id="interface" class="w-56">
			{form.interface === 'auto' ? 'Automatic' : form.interface}
			{#if net && (form.interface === 'auto' ? net.source !== 'setting' : form.interface === net.interface)}
				<span class="text-muted-foreground">· {net.ip}</span>
			{/if}
		</Select.Trigger>
		<Select.Content align="end">
			<Select.Item value="auto" label="Automatic">Automatic <span class="text-muted-foreground">· the default route</span></Select.Item>
			{#each data.about.server.interfaces as i (i)}<Select.Item value={i} label={i}>{i}</Select.Item>{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

<ConfirmDialog bind:open={deletingLogs} title="Delete the logs of all machines?" onconfirm={() => run(() => api.del('/logs'), 'Logs deleted')}>
	Each machine still shows what it started last.
</ConfirmDialog>

{#if form}
	<Card.Root>
		<Card.Header>
			<Card.Title>Server</Card.Title>
			<Card.Description>For everyone.</Card.Description>
		</Card.Header>
		<form class="contents" novalidate onsubmit={saveServer}>
			<Card.Content class="divide-y">
				{@render row('update-time', 'Update time', 'All images are updated daily at this time.', timeControl)}
				{@render row('menu-timeout', 'Menu timeout', 'Seconds until the local disk boots, 0 waits.', timeoutControl, timeoutOK ? '' : '0 to 3600 seconds')}
				<!-- set with --interface: only the box About shows it -->
				{#if net?.source !== 'flag'}
					{@render row('interface', 'Interface', 'The network of your machines.', interfaceControl)}
				{/if}
				<!-- both belong together: no line between them -->
				<div class="grid gap-4 py-4 *:py-0">
					{@render row('automatic-scan', 'Automatic scan', 'When off, click Search in Add machine to find new machines.', scanControl)}
					{@render row('scan-every', 'Scan interval', 'Seconds between two scans.', scanEveryControl, lookOK ? '' : '30 to 86400 seconds')}
				</div>
				{@render row('web-address', 'Address of the web UI', 'For the QR codes, when the web UI is behind a proxy.', webAddressControl, webError)}
				{@render row('linux-screen', 'Screen of Linux and Windows Setup', 'See and control them in the browser.', linuxScreenControl)}
				{#if !data.about.build.slim}<div class="grid gap-4 py-4 *:py-0">
					{@render row('zero-touch', 'Zero touch', 'Select machines in the list and install them with nobody in front of them.', zeroTouchControl, '', undefined, 'Experimental')}
					{@render row('zero-touch-hours', 'Plans end after', 'Hours until a machine that waits is no longer installed.', planHoursControl, plansOK ? '' : '1 to 720 hours')}
				</div>{/if}
				{@render row(
					'secure-boot',
					'Secure Boot',
					'Turn off only if a machine does not reach the menu.',
					secureBootControl
				)}
				{#if data.secureBootKey}
					{@render row('', 'Secure Boot key', 'Compare it when you enroll it at a machine.', secureBootKey)}
				{/if}
				{#if !data.about.build.slim}{@render row(
					'windows-port',
					'Windows share port',
					'Port of the share for Windows Setup.',
					portControl,
					portOK ? '' : '1 to 65535'
				)}{/if}
				{@render row('', 'API tokens', 'For scripts and Home Assistant.', tokensControl)}
			</Card.Content>
			<Card.Footer class="justify-end gap-2">
				{#if dirty}<Button variant="ghost" disabled={savingServer} onclick={fresh}>Discard changes</Button>{/if}
				<Button type="submit" disabled={savingNow || !dirty || !timeoutOK || !portOK || !lookOK || !plansOK || !form.update_time} loading={savingServer}>Save</Button>
			</Card.Footer>
		</form>
	</Card.Root>
	<Card.Root>
		<Card.Header>
			<Card.Title>Logs</Card.Title>
		</Card.Header>
		<Card.Content class="divide-y">
			{@render row('keep-logs', 'Keep logs for', 'What your machines did at each start. 20 MiB at most, then the oldest go.', keepLogsControl)}
			{@render row('', 'Logs of the machines', `${bytes(data.about.logs)} now.`, deleteLogsControl)}
			<Fold id="server-log" title="Server log" titleClass="text-sm leading-none" description="Since PXEChamp was started, 500 lines at most." open={logOpen} onchange={(open) => (logOpen = open)} class="pt-4">
				<div class="pt-4">
					<SystemLog url="/api/log" name="pxechamp" label="Server log" noAnswer="PXEChamp did not answer." bad={/ level=(WARN|ERROR) /} />
				</div>
			</Fold>
		</Card.Content>
	</Card.Root>
{/if}

<Card.Root>
	<Card.Header>
		<Card.Title>Splash pictures</Card.Title>
		<Card.Description>Click a picture to turn it on or off. PNG, 1024&nbsp;×&nbsp;768.</Card.Description>
		<Card.Action>
			<input type="file" accept="image/png" multiple hidden bind:this={fileInput} onchange={uploadPictures} />
			<Button variant="outline" loading={uploading} onclick={() => fileInput.click()}><PlusIcon /> Add picture</Button>
		</Card.Action>
	</Card.Header>
	<Card.Content>
		<div class="grid grid-cols-2 gap-4 sm:grid-cols-3">
			{#each data.splash as p (p.name)}
				<figure class="grid content-start gap-2">
					<label class="relative block cursor-pointer">
						<img
							src="/api/splash/{encodeURIComponent(p.name)}"
							alt=""
							class="bg-muted aspect-[4/3] w-full rounded-md object-cover {p.on ? 'ring-primary ring-2' : 'ring-foreground/10 opacity-60 ring-1'}"
						/>
						<Checkbox
							bind:checked={() => p.on, (on) => setPicture(p.name, on)}
							aria-label="Show {p.name}"
							class="bg-background dark:bg-background ring-background absolute top-2 left-2 size-5 ring-2"
						/>
					</label>
					<figcaption class="flex items-center justify-between gap-2 text-sm">
						<span class="grid min-w-0">
							<span class="truncate font-medium" title={p.name}>{p.name}</span>
							<span class="text-muted-foreground text-xs">{p.width} × {p.height} · {bytes(p.size)}</span>
						</span>
						{#if p.built_in}
							<Badge variant="secondary">Built-in</Badge>
						{:else}
							<Button variant="ghost" size="icon-sm" title="Delete" aria-label="Delete {p.name}" onclick={() => ((picture = p.name), (deletingPicture = true))}>
								<TrashIcon />
							</Button>
						{/if}
					</figcaption>
				</figure>
			{/each}
		</div>
	</Card.Content>
</Card.Root>

<ConfirmDialog bind:open={deletingPicture} title="Delete {picture}?" onconfirm={() => run(() => api.del(`/splash/${encodeURIComponent(picture)}`), `${picture} deleted`)}>
	Deletes the file from the server.{onlyOn(picture) ? ' Midnight shows instead.' : ''}
</ConfirmDialog>

<Card.Root>
	<Card.Header>
		<Card.Title>Password</Card.Title>
	</Card.Header>
	<!-- contents: the form adds no box, so the card spaces content and footer as usual -->
	<form class="contents" novalidate onsubmit={savePassword} oninput={() => (pwError = '')}>
		<input type="text" name="username" autocomplete="username" value="admin" hidden />
		<Card.Content class="divide-y">
			{@render row('current', 'Current password', '', pwInput, '', 'current')}
			{@render row('password', 'New password', 'Logs out every other browser.', pwInput, pwError, 'password')}
			{@render row('again', 'New password again', '', pwInput, '', 'again')}
		</Card.Content>
		<Card.Footer class="justify-end">
			<Button type="submit" disabled={!pwFilled} loading={saving}>Change password</Button>
		</Card.Footer>
	</form>
</Card.Root>

{#snippet value(text, tooltip = undefined)}
	<!-- long ones (a path) wrap instead of pushing out of the card -->
	<span class="block font-mono text-sm break-all sm:max-w-[min(28rem,45vw)] sm:text-right" title={tooltip}>{text}</span>
{/snippet}
{#snippet interfaceValue()}{@render value(`${srv.net.interface} · ${srv.net.ip}`)}{/snippet}
{#snippet pxeValue()}{@render value('Off')}{/snippet}
{#snippet listenValue()}{@render value(srv.listen)}{/snippet}
{#snippet dataValue()}{@render value(srv.data)}{/snippet}
{#snippet versionValue()}{@render value(build.version + (build.dev ? ' (dev)' : ''))}{/snippet}
{#snippet licencesValue()}<a href="/THIRD-PARTY.txt" target="_blank" class="hover:text-link inline-block py-2 text-sm underline underline-offset-4">Licence texts</a>{/snippet}

{#if srv}
	<Card.Root>
		<Card.Header>
			<Card.Title>About</Card.Title>
		</Card.Header>
		<Card.Content class="divide-y">
			{@render row('', 'Version', `Build ${build.commit}${build.time ? `, ${dateTime(build.time)}` : ''}`, versionValue)}
			{@render row('look-for-releases', 'Look for new versions of PXEChamp', 'Once a day at GitHub.', releasesControl)}
			{@render row(
				'',
				'Data directory',
				data.about.total ? `${bytes(data.about.free)} free of ${bytes(data.about.total)}, set with --data.` : 'Set with --data.',
				dataValue
			)}
			{@render row('', 'Listen address', 'Set with --listen.', listenValue)}
			{#if srv.net.source === 'flag'}
				{@render row('', 'Interface', 'Set with --interface.', interfaceValue)}
			{/if}
			{#if !srv.pxe}
				{@render row('', 'ProxyDHCP and TFTP', 'Dev builds need --interface.', pxeValue)}
			{/if}
			{@render row('', 'Licences', 'Free software, GPL version 3.', licencesValue)}
		</Card.Content>
	</Card.Root>
{/if}
