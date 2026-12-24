<script lang="ts">
	import { dayLabel, hourLabel, kst, rainShort, round1 } from '$lib/format';
	import type { Timeline } from '$lib/types';
	import { rainLikely, slotIcon, tempColor } from '$lib/weather';
	import Icon from './Icon.svelte';

	let {
		tl,
		selected,
		meteo = false,
		cw = 52,
		onselect,
		onhover
	}: {
		tl: Timeline;
		selected: number;
		/** PC: 이름 띠가 붙은 강수량 막대·확률·바람·습도 줄. 폰은 물방울 확률과 강수량 글자만 */
		meteo?: boolean;
		cw?: number;
		onselect: (i: number) => void;
		onhover?: (i: number | null) => void;
	} = $props();

	let scroller: HTMLDivElement | undefined = $state();

	const slots = $derived(tl.slots);
	const n = $derived(slots.length);
	const W = $derived(n * cw);

	const nowIdx = $derived.by(() => {
		const i = slots.findIndex((s) => s.phase === 'now');
		if (i >= 0) return i;
		const f = slots.findIndex((s) => s.phase === 'future');
		return f >= 0 ? f : n - 1;
	});

	const cols = $derived(
		slots.map((s, i) => {
			const dayStart = i === 0 || kst(s.t).h === 0;
			const mm = s.wet && s.pcp ? s.pcp.mm : 0;
			return {
				s,
				i,
				x: i * cw,
				dayStart,
				icon: slotIcon(s, tl.daily),
				mm,
				mmLabel: mm > 0 ? (s.pcp?.code != null ? '' : String(round1(mm))) : '',
				code: s.pcp?.code ?? 0
			};
		})
	);
	// 날짜 줄: 하루치 칸 위에 걸치고, 옆으로 넘겨도 이름이 왼쪽에 남는다. 칸이 한둘뿐인 끝 날은 "28일"만
	const days = $derived.by(() => {
		const out: { i: number; n: number }[] = [];
		for (const c of cols) {
			if (c.dayStart) out.push({ i: c.i, n: 0 });
			out[out.length - 1].n++;
		}
		return out.map((d) => {
			const t = slots[d.i].t;
			const full = dayLabel(t, tl.now);
			return { ...d, today: full.startsWith('오늘'), label: d.n * cw < 120 ? `${kst(t).d}일` : full };
		});
	});

	// 세로 배치. 위에서부터: (날짜 줄은 svg 위 HTML), 시각, 아이콘, 기온 선, 기온 숫자, 기상 줄들
	const DAY = 26,
		HOUR = 28,
		ICON = 34,
		CHART = 84,
		TEMP = 26,
		LBL = 20,
		POP = 20,
		AMT = 16,
		ARW = 26,
		WND = 20,
		HUM = 22,
		BOTTOM = 6;
	const yIcon = HOUR;
	const yChart = yIcon + ICON;
	const yTemp = yChart + CHART;
	// 기상 줄마다 위에 이름 띠(LBL)를 따로 둔다. 값과 같은 줄에 이름을 쓰면 첫 칸 값과 겹친다
	const yPcpL = yTemp + TEMP;
	const yPcp = yPcpL + LBL;
	// 비·눈 예보가 하나도 없으면 강수량 자리를 비워 두지 않는다
	const wet = $derived(cols.some((c) => c.mm > 0 || c.code > 0));
	const PCP = $derived(wet ? 40 : 0);
	const yPop = $derived(meteo ? yPcp + PCP : yPcpL);
	const yArwL = $derived(yPop + POP);
	const yArw = $derived(yArwL + LBL);
	const yWnd = $derived(yArw + ARW);
	const yHumL = $derived(yWnd + WND);
	const yHum = $derived(yHumL + LBL);
	const H = $derived((meteo ? yHum + HUM : yPop + POP + (wet ? AMT : 0)) + BOTTOM);
	const rows = $derived(
		meteo
			? [
					{ y: yPcpL, label: wet ? '강수량 mm · 강수확률' : '강수확률' },
					{ y: yArwL, label: '바람 m/s' },
					{ y: yHumL, label: '습도' }
				]
			: []
	);

	const cx = (i: number) => i * cw + cw / 2;
	// 지금 칸의 왼쪽 경계. 칸 가운데에 두면 글자 위를 지나간다.
	const nowX = $derived(nowIdx * cw);

	const temps = $derived(slots.map((s) => s.tmp).filter((t): t is number => t != null));
	const tmax = $derived(temps.length ? Math.max(...temps) : 1);
	const tmin = $derived(temps.length ? Math.min(...temps) : 0);
	const pad = 12;
	const yOf = (t: number) => yChart + pad + ((tmax - t) / Math.max(1, tmax - tmin)) * (CHART - 2 * pad);

	// 기온 선: 단조 3차 곡선(Fritsch–Carlson). 값 사이를 부드럽게 잇되 실제 값보다 튀어 오르지 않는다.
	// 실측·추정·예보 구간마다 따로 그리지만 접선은 전체에서 구해서 이음매가 꺾이지 않는다.
	type Seg = { d: string; area: string; kind: 'past' | 'est' | 'fut' };
	const segs = $derived.by(() => {
		const ys = slots.map((s) => (s.tmp == null ? null : yOf(s.tmp)));
		const dk = (i: number) => (ys[i] != null && ys[i + 1] != null ? (ys[i + 1]! - ys[i]!) / cw : null);
		const m = ys.map((_, i) => {
			const a = i > 0 ? dk(i - 1) : null,
				b = dk(i);
			if (a == null) return b ?? 0;
			if (b == null) return a;
			if (a * b <= 0) return 0;
			// 조화 평균: 단조성을 지키면서 가파른 쪽에 덜 끌려간다
			return (2 * a * b) / (a + b);
		});
		const base = yChart + CHART;
		const out: Seg[] = [];
		let cur: Seg | null = null;
		let x0 = 0,
			curEnd = 0;
		const close = () => {
			if (cur) cur.area += ` L${cx(curEnd).toFixed(1)},${base} L${x0.toFixed(1)},${base} Z`;
		};
		for (let i = 0; i < n - 1; i++) {
			const a = ys[i],
				b = ys[i + 1];
			if (a == null || b == null) {
				close();
				cur = null;
				continue;
			}
			const kind: Seg['kind'] =
				i + 1 <= nowIdx ? (slots[i].estimated || slots[i + 1].estimated ? 'est' : 'past') : 'fut';
			const xa = cx(i),
				xb = cx(i + 1),
				h = cw / 3;
			const c = ` C${(xa + h).toFixed(1)},${(a + m[i] * h).toFixed(1)} ${(xb - h).toFixed(1)},${(b - m[i + 1] * h).toFixed(1)} ${xb.toFixed(1)},${b.toFixed(1)}`;
			if (!cur || cur.kind !== kind) {
				close();
				const mv = `M${xa.toFixed(1)},${a.toFixed(1)}`;
				cur = { d: mv, area: mv, kind };
				x0 = xa;
				out.push(cur);
			}
			cur.d += c;
			cur.area += c;
			curEnd = i + 1;
		}
		close();
		return out;
	});

	// 선 색: 기온 눈금을 차트 높이에 그대로 깐다(위 = 최고, 아래 = 최저)
	const gradStops = $derived.by(() => {
		const k = 6;
		return Array.from({ length: k + 1 }, (_, j) => {
			const off = j / k;
			return { off, color: tempColor(tmax - (tmax - tmin) * off) };
		});
	});
	const gy1 = $derived(yChart + pad);
	const gy2 = $derived(yChart + CHART - pad);
	const uid = Math.random().toString(36).slice(2, 8);

	const band = $derived.by(() => {
		let a = -1,
			b = -1;
		for (let i = nowIdx; i < n; i++) {
			if (slots[i].h === 1) {
				if (a < 0) a = i;
				b = i;
			} else if (a >= 0) break;
		}
		return a >= 0 ? { x: a * cw, w: (b - a + 1) * cw } : null;
	});

	export function scrollToIndex(i: number, where = 0.3, smooth = true) {
		if (!scroller) return;
		const left = Math.max(0, cx(i) - scroller.clientWidth * where);
		scroller.scrollTo({ left, behavior: smooth ? 'smooth' : 'auto' });
	}

	function ensureVisible(i: number) {
		if (!scroller) return;
		const x = cx(i);
		if (x < scroller.scrollLeft + cw || x > scroller.scrollLeft + scroller.clientWidth - cw) scrollToIndex(i, 0.5);
	}

	// 처음 그릴 때와 장소가 바뀔 때 '지금'(또는 선택 칸)으로 넘긴다.
	// 새 자료가 오면(저장해 둔 타임라인 → 새로 받은 타임라인, 5분마다 갱신, 앱으로 돌아옴) '지금' 칸이
	// 옮겨 가므로 다시 맞춘다. 사용자가 직접 넘겨 본 뒤에는 그대로 둔다(1분 넘게 다른 앱에 있다 오면 다시 따라감).
	let shownFor = '';
	let shownNow = '';
	let userMoved = false;
	$effect(() => {
		const key = `${tl.place.nx},${tl.place.ny},${tl.place.region ?? ''}`;
		if (!scroller || !n) return;
		if (shownFor !== key) {
			shownFor = key;
			shownNow = tl.now;
			userMoved = false;
			scrollToIndex(selected >= 0 ? selected : nowIdx, 0.3, false);
		} else if (shownNow !== tl.now) {
			shownNow = tl.now;
			if (!userMoved && selected === nowIdx) scrollToIndex(nowIdx, 0.3, false);
		}
	});
	$effect(() => {
		let hiddenAt = 0;
		const onVis = () => {
			if (document.visibilityState === 'hidden') hiddenAt = Date.now();
			else if (hiddenAt && Date.now() - hiddenAt > 60_000) userMoved = false;
		};
		document.addEventListener('visibilitychange', onVis);
		return () => document.removeEventListener('visibilitychange', onVis);
	});
	const moved = () => (userMoved = true);

	function key(e: KeyboardEvent) {
		let i = selected;
		if (e.key === 'ArrowRight') i = Math.min(n - 1, selected + 1);
		else if (e.key === 'ArrowLeft') i = Math.max(0, selected - 1);
		else if (e.key === 'Home') i = 0;
		else if (e.key === 'End') i = n - 1;
		else return;
		e.preventDefault();
		onselect(i);
		ensureVisible(i);
	}

	const wsdShort = (s: (typeof slots)[number]) =>
		s.wsd != null ? String(Math.round(s.wsd)) : s.wsd_code ? ['', '약', '중', '강'][s.wsd_code] ?? '' : '';
</script>

<div class="scroller" role="presentation" bind:this={scroller} onpointerdown={moved} onwheel={moved} ontouchstart={moved}>
	<div class="days" style="height:{DAY}px" aria-hidden="true">
		{#each days as d (d.i)}
			<div class:today={d.today} style="width:{d.n * cw}px"><span>{d.label}</span></div>
		{/each}
	</div>
	<svg
		width={W}
		height={H}
		viewBox="0 0 {W} {H}"
		role="slider"
		tabindex="0"
		aria-label="시간별 타임라인. 왼쪽 오른쪽 화살표로 칸을 고릅니다"
		aria-valuemin={0}
		aria-valuemax={n - 1}
		aria-valuenow={selected}
		aria-valuetext={slots[selected] ? `${dayLabel(slots[selected].t, tl.now)} ${hourLabel(slots[selected].t)}` : ''}
		onkeydown={key}
		onpointerleave={() => onhover?.(null)}
	>
		<defs>
			<linearGradient id="tg-{uid}" gradientUnits="userSpaceOnUse" x1="0" x2="0" y1={gy1} y2={gy2}>
				{#each gradStops as g (g.off)}<stop offset={g.off} stop-color={g.color} />{/each}
			</linearGradient>
			<linearGradient id="ta-{uid}" gradientUnits="userSpaceOnUse" x1="0" x2="0" y1={gy1} y2={yChart + CHART}>
				{#each gradStops as g (g.off)}<stop
						offset={g.off}
						stop-color={g.color}
						stop-opacity={0.26 * (1 - g.off) + 0.02}
					/>{/each}
			</linearGradient>
			<linearGradient id="rb-{uid}" x1="0" x2="0" y1="0" y2="1">
				<stop offset="0" stop-color="var(--bar-rain)" />
				<stop offset="1" stop-color="var(--bar-rain)" stop-opacity="0.45" />
			</linearGradient>
			<linearGradient id="nl-{uid}" gradientUnits="userSpaceOnUse" x1="0" x2="0" y1="0" y2={H}>
				<stop offset="0" stop-color="var(--accent)" />
				<stop offset="1" stop-color="var(--accent)" stop-opacity="0.1" />
			</linearGradient>
		</defs>

		<!-- 1시간 띠, 실측(과거) 배경 -->
		{#if band}
			<rect x={band.x} y="0" width={band.w} height={H} fill="var(--tl-band)" />
		{/if}
		<rect x="0" y="0" width={Math.max(0, nowX)} height={H} fill="var(--tl-past)" />

		<!-- 날짜 구분선 -->
		{#each cols as c (c.i)}
			{#if c.dayStart && c.i > 0}
				<line x1={c.x + 0.5} x2={c.x + 0.5} y1="0" y2={H} stroke="var(--line-2)" stroke-dasharray="2 4" />
			{/if}
		{/each}

		<!-- 선택 칸: 옅게 채운 둥근 기둥 -->
		{#if selected >= 0 && selected < n}
			<rect
				x={selected * cw + 3}
				y="1"
				width={cw - 6}
				height={H - 2}
				rx="14"
				class="sel"
			/>
		{/if}

		<!-- 지금 세로선: 왼쪽은 지난 기록, 오른쪽은 예보 -->
		<line x1={nowX} x2={nowX} y1="0" y2={H} stroke="url(#nl-{uid})" stroke-width="1.5" />

		{#each cols as c (c.i)}
			{#if c.s.phase === 'now'}
				<rect x={c.x + cw / 2 - 18} y="5" width="36" height="20" rx="10" fill="var(--accent)" />
				<text x={c.x + cw / 2} y="19" text-anchor="middle" class="tag">지금</text>
			{:else}
				<text x={c.x + cw / 2} y="19" text-anchor="middle" class="hour" class:selh={c.i === selected}
					>{hourLabel(c.s.t)}</text
				>
			{/if}
			<g transform="translate({c.x + cw / 2 - 12},{yIcon + 4})" opacity={c.i < nowIdx ? 0.6 : 1}>
				<Icon name={c.icon} size={24} />
			</g>
			{#if c.s.tmp != null}
				<text
					x={c.x + cw / 2}
					y={yTemp + 16}
					text-anchor="middle"
					class="temp"
					class:pastt={c.i < nowIdx}
					class:selt={c.i === selected}
					><!-- 보이지 않는 °를 앞에 두어 숫자 자체가 칸 가운데(아이콘 아래)에 선다 --><tspan fill-opacity="0"
						>°</tspan
					>{Math.round(c.s.tmp)}°</text
				>
			{/if}
			{#if meteo && (c.mm > 0 || c.code > 0)}
				{@const bh = c.code > 0 ? [0, 5, 12, 22][c.code] : Math.min(22, Math.max(2, c.mm * 6))}
				{@const bw = Math.max(6, cw * 0.4)}
				<rect
					x={c.x + cw / 2 - bw / 2}
					y={yPcp + PCP - bh - 2}
					width={bw}
					height={bh}
					rx={Math.min(3, bh / 2)}
					fill="url(#rb-{uid})"
				/>
				<text x={c.x + cw / 2} y={yPcp + PCP - bh - 5} text-anchor="middle" class="small hi">{c.mmLabel}</text>
			{/if}
			{#if c.s.pop != null}
				<g class="small" class:hi={rainLikely(c.s.wet, c.s.pop)}>
					{#if !meteo}
						<!-- 물방울: 글자 너비(한 자리 약 7px)만큼 왼쪽으로 -->
						<path
							d="M0-4.2C1.6-2 2.9-.6 2.9 1.1a2.9 2.9 0 0 1-5.8 0C-2.9-.6-1.6-2 0-4.2z"
							transform="translate({c.x + cw / 2 - 5 - 3.5 * String(c.s.pop).length},{yPop + 10})"
						/>
					{/if}
					<text x={c.x + cw / 2 + (meteo ? 0 : 5)} y={yPop + 14} text-anchor="middle">{c.s.pop}%</text>
				</g>
			{/if}
			{#if !meteo}
				<text x={c.x + cw / 2} y={yPop + POP + 11} text-anchor="middle" class="small hi">{rainShort(c.s)}</text>
			{/if}
			{#if meteo}
				{#if c.s.vec != null && (c.s.wsd == null || c.s.wsd >= 0.5)}
					<g transform="translate({c.x + cw / 2},{yArw + ARW / 2}) rotate({(c.s.vec + 180) % 360}) translate(-7,-7)">
						<Icon name="arrow" size={14} color="var(--text-3)" />
					</g>
				{/if}
				<text x={c.x + cw / 2} y={yWnd + 14} text-anchor="middle" class="small">{wsdShort(c.s)}</text>
				<text x={c.x + cw / 2} y={yHum + 14} text-anchor="middle" class="small"
					>{c.s.reh != null ? `${Math.round(c.s.reh)}%` : ''}</text
				>
			{/if}
		{/each}

		<!-- 기온 선: 아래로 번지는 면 + 기온 색 선. 지난 구간 선은 옅게, 추정은 점선 -->
		{#each segs as sg, k (k)}
			<path d={sg.area} fill="url(#ta-{uid})" />
		{/each}
		{#each segs as sg, k (k)}
			<path
				d={sg.d}
				fill="none"
				stroke="url(#tg-{uid})"
				stroke-width={sg.kind === 'fut' ? 2.5 : 2}
				stroke-linecap="round"
				stroke-linejoin="round"
				stroke-dasharray={sg.kind === 'est' ? '3 4' : undefined}
				opacity={sg.kind === 'fut' ? 1 : 0.5}
			/>
		{/each}
		{#if slots[selected]?.tmp != null}
			{@const st = slots[selected].tmp as number}
			<circle cx={cx(selected)} cy={yOf(st)} r="7" fill={tempColor(st)} opacity="0.22" />
			<circle cx={cx(selected)} cy={yOf(st)} r="4" fill="var(--page)" stroke={tempColor(st)} stroke-width="2.5" />
		{/if}

		<!-- 누르는 영역 -->
		{#each cols as c (c.i)}
			<rect
				x={c.x}
				y="0"
				width={cw}
				height={H}
				fill="transparent"
				class="hit"
				role="presentation"
				onclick={() => onselect(c.i)}
				onpointerenter={(e) => e.pointerType === 'mouse' && onhover?.(c.i)}
			/>
		{/each}
	</svg>
	{#each rows as r (r.y)}
		<div class="strip" style="top:{DAY + r.y}px;width:{W}px;height:{LBL}px" aria-hidden="true"><span>{r.label}</span></div>
	{/each}
</div>

<style>
	.scroller {
		position: relative;
		overflow-x: auto;
		overflow-y: hidden;
		-webkit-overflow-scrolling: touch;
		overscroll-behavior-x: contain;
		scrollbar-width: none;
	}
	.scroller::-webkit-scrollbar {
		display: none;
	}
	.days {
		display: flex;
	}
	.days > div {
		flex: none;
		font-size: 13px;
		font-weight: 600;
		line-height: 26px;
		white-space: nowrap;
		color: var(--text-3);
	}
	.days > div + div {
		border-left: 1px dashed var(--line-2);
	}
	.days .today {
		color: var(--text);
		font-weight: 700;
	}
	/* 줄 이름: 값 위의 얇은 띠. 누름은 아래 칸으로 통과시킨다 */
	.strip {
		position: absolute;
		left: 0;
		border-top: 1px solid var(--line);
		font-size: 11px;
		font-weight: 600;
		line-height: 20px;
		white-space: nowrap;
		color: var(--text-3);
		pointer-events: none;
	}
	/* 옆으로 넘겨도 지금 보는 날짜와 줄 이름이 왼쪽에 남는다 */
	.days span,
	.strip span {
		position: sticky;
		left: 0;
		display: inline-block;
		padding: 0 12px;
	}
	svg {
		display: block;
		font-family: inherit;
		font-variant-numeric: tabular-nums;
		user-select: none;
		-webkit-user-select: none;
		touch-action: pan-x pan-y;
		outline: none;
	}
	svg:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	text {
		font-size: 13px;
	}
	.small,
	.small text {
		font-size: 12px;
		font-weight: 500;
		fill: var(--text-3);
	}
	.small.hi,
	.small.hi text {
		fill: var(--accent-text);
		font-weight: 700;
	}
	.tag {
		font-size: 12px;
		font-weight: 700;
		fill: #fff;
	}
	.sel {
		fill: var(--tl-sel);
	}
	.temp {
		fill: var(--text);
		font-size: 15px;
		font-weight: 600;
	}
	.temp.pastt {
		fill: var(--text-3);
		font-weight: 500;
	}
	.temp.selt {
		fill: var(--text);
		font-weight: 800;
	}
	.hour {
		fill: var(--text-3);
		font-weight: 500;
	}
	.hour.selh {
		fill: var(--accent-text);
		font-weight: 700;
	}
	.hit {
		cursor: pointer;
	}
</style>
