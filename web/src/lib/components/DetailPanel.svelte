<script lang="ts">
	// 고른 칸 자세히: 머리(시각·기온·날씨) + 이름-값 칸들. 칸 자리는 늘 같다(시각을 바꿔 봐도 눈이 따라다니지 않게).
	import { amountText, dayLabel, deg, isSnowy, kst, relDay, weatherWord, windText } from '$lib/format';
	import type { Timeline } from '$lib/types';
	import { rainLikely, slotIcon } from '$lib/weather';
	import Icon from './Icon.svelte';

	// 미세먼지 등급 점 색: 좋음·보통·나쁨·매우나쁨
	const AIR_COLOR: Record<number, string> = { 1: '#3d8bfd', 2: '#2fa36b', 3: '#e8873a', 4: '#d64545' };
	const DAY = 86400_000;

	let { tl, idx, onnow }: { tl: Timeline; idx: number; onnow: () => void } = $props();

	const s = $derived(tl.slots[idx]);
	const isNow = $derived(s?.phase === 'now');

	const title = $derived.by(() => {
		if (!s) return '';
		const p = kst(s.t);
		return isNow ? `지금 ${p.h}시` : `${dayLabel(s.t, tl.now)} ${p.h}시${s.h === 3 ? `~${(p.h + 3) % 24 || 24}시` : ''}`;
	});

	// 먼 칸은 강약만 있고 서버 문구가 늘 '약한 비'다. 눈이면 '약한 눈'으로 바꿔 말한다
	const pcp = $derived(s && s.wet ? amountText(s.pcp).replace('비', isSnowy(s.pty) ? '눈' : '비') : '');
	const sno = $derived(s && s.sno && s.sno.mm > 0 ? amountText(s.sno, 'cm') : '');
	/** "비 2.5mm". 강약만 있는 칸은 "약한 비"가 날씨까지 말해 준다 */
	const word = $derived(!s ? '' : s.pcp?.code != null && pcp ? pcp : [weatherWord(s), pcp].filter(Boolean).join(' '));
	const wind = $derived(s ? windText(s) : '');
	const air = $derived(isNow && tl.air && tl.air.grade > 0 ? tl.air : null);

	/** 하루 전 같은 시각과의 차이: 지금이면 요약 값, 아니면 24시간 전 시각을 담은 칸 */
	const diff = $derived.by(() => {
		if (!s || s.tmp == null) return null;
		const target = Date.parse(s.t) - DAY;
		const before =
			(isNow ? tl.summary.yesterday_same_hour?.tmp : null) ??
			tl.slots.find((x) => {
				const t0 = Date.parse(x.t);
				return t0 <= target && target < t0 + (x.h || 1) * 3600_000;
			})?.tmp;
		return before == null ? null : Math.round(s.tmp - before);
	});
</script>

{#if s}
	{@const icon = slotIcon(s, tl.daily)}
	<section class="panel" aria-live="polite" aria-label="선택한 칸 자세히">
		<div class="head">
			<span class="icon"><Icon name={icon} size={32} /></span>
			<div class="when">
				<span class="title">{title}</span>
				<div class="now">
					<span class="temp">{deg(s.tmp)}</span>
					<span class="word">{word}</span>
					{#if s.feels != null}<span class="feel">체감 {deg(s.feels)}</span>{/if}
				</div>
			</div>
			{#if !isNow}<button type="button" class="pill" onclick={onnow}>지금으로</button>{/if}
		</div>
		<div class="tiles">
			<div class="tile">
				<span class="tl">강수확률</span>
				<span class="tv" class:hi={rainLikely(s.wet, s.pop)}>{s.pop != null ? `${s.pop}%` : '–'}</span>
			</div>
			<div class="tile">
				<span class="tl">{sno ? '적설' : '강수량'}</span>
				<span class="tv" class:hi={s.wet}>{sno || pcp || (s.wet ? '조금' : '없음')}</span>
				{#if s.wet}<span class="ts">{s.h === 3 ? '3시간' : '1시간'}</span>{/if}
			</div>
			<div class="tile">
				<span class="tl">바람</span>
				{#if s.wsd != null && s.wsd < 0.5}
					<span class="tv">고요</span>
				{:else}
					<span class="tv wind">
						{#if s.vec != null}
							<span class="arw" style="transform:rotate({(s.vec + 180) % 360}deg)"
								><Icon name="arrow" size={14} color="var(--text-3)" /></span
							>
						{/if}
						{s.wsd != null ? `${Math.round(s.wsd)}m/s` : wind.replace(/^\S+ | 바람$/g, '') || '–'}
					</span>
					<span class="ts">{wind.split(' ')[0]}</span>
				{/if}
			</div>
			<div class="tile">
				<span class="tl">습도</span>
				<span class="tv">{s.reh != null ? `${Math.round(s.reh)}%` : '–'}</span>
			</div>
			<div class="tile">
				<!-- 이름과 값이 한 문장으로 읽힌다: "어제보다 3° 낮음". 내일 칸은 오늘과, 모레 칸은 내일과 견준다 -->
				<span class="tl">{relDay(Date.parse(s.t) - DAY, tl.now) || '전날'}{diff === 0 ? '와' : '보다'}</span>
				<span class="tv">{diff == null ? '–' : diff === 0 ? '비슷함' : `${Math.abs(diff)}° ${diff > 0 ? '높음' : '낮음'}`}</span>
			</div>
			{#if air}
				<div class="tile">
					<span class="tl">{air.label}</span>
					<span class="tv air"><i style="background:{AIR_COLOR[air.grade] ?? 'var(--text-4)'}"></i>{air.text}</span>
				</div>
			{/if}
		</div>
	</section>
{/if}

<style>
	.panel {
		margin: 8px 16px 0;
		padding: 14px;
		border: 1px solid color-mix(in srgb, var(--sky-bottom, var(--line)) 14%, var(--line));
		border-radius: 18px;
		background: linear-gradient(
			160deg,
			color-mix(in srgb, var(--sky-bottom, var(--surface-2)) 10%, var(--surface-2)),
			var(--surface-2) 75%
		);
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.icon {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 48px;
		height: 48px;
		flex: none;
		border-radius: 12px;
		background: var(--surface);
	}
	.when {
		flex-grow: 1;
		min-width: 0;
	}
	.title {
		font-size: 13px;
		font-weight: 600;
		color: var(--text-3);
	}
	.now {
		display: flex;
		align-items: baseline;
		gap: 2px 8px;
		flex-wrap: wrap;
	}
	.temp {
		font-size: 28px;
		font-weight: 700;
		line-height: 1.15;
		font-variant-numeric: tabular-nums;
	}
	.word {
		font-size: 15px;
		font-weight: 600;
	}
	.feel {
		font-size: 14px;
		color: var(--text-2);
	}
	/* 타임라인의 '지금' 표시와 같은 파란 계열 칩. 보이는 높이는 32px, 누르는 영역은 44px */
	.pill {
		position: relative;
		display: inline-flex;
		align-items: center;
		gap: 4px;
		height: 32px;
		padding: 0 12px 0 10px;
		border: 1px solid var(--accent-border);
		border-radius: 16px;
		background: var(--accent-weak);
		color: var(--accent-text);
		font: inherit;
		font-size: 13px;
		font-weight: 600;
		flex: none;
		cursor: pointer;
		transition: background 0.15s;
	}
	.pill::before {
		content: '';
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: var(--accent);
	}
	.pill::after {
		content: '';
		position: absolute;
		inset: -6px -2px;
	}
	.pill:hover {
		background: color-mix(in srgb, var(--accent-weak), var(--accent) 12%);
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 6px;
	}
	.tile {
		display: grid;
		grid-template-columns: auto 1fr;
		column-gap: 4px;
		align-content: start;
		align-items: baseline;
		padding: 8px 10px;
		border-radius: 10px;
		background: var(--surface);
		min-width: 0;
	}
	.tl,
	.ts {
		font-size: 12px;
		color: var(--text-3);
		white-space: nowrap;
	}
	.tl {
		font-weight: 600;
	}
	/* 보조 값(1시간·북풍)은 이름 옆에. 줄을 따로 쓰지 않아 카드가 낮다 */
	.ts {
		grid-area: 1 / 2;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.tv {
		grid-column: 1 / -1;
		display: flex;
		align-items: center;
		gap: 4px;
		font-size: 17px;
		font-weight: 700;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
		overflow: hidden;
	}
	.tv.hi {
		color: var(--accent-text);
	}
	.arw {
		display: inline-flex;
	}
	.air i {
		width: 8px;
		height: 8px;
		flex: none;
		border-radius: 50%;
	}
	@media (max-width: 359px) {
		.tiles {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	@media (min-width: 720px) {
		.tiles {
			grid-template-columns: repeat(6, minmax(0, 1fr));
		}
	}
</style>
