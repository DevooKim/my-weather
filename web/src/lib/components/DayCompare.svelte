<script lang="ts">
	// 어제·오늘·내일·모레를 0시부터 3시간 간격으로 한 표에. 같은 시각끼리 줄을 맞춰 비교가 쉽다.
	// PC는 날짜가 줄, 폰은 날짜가 열(칸이 두 배 넓어진다). 마크업은 같고 CSS로만 뒤집는다.
	// 칸 바탕은 기온 색(차트·일별 막대와 같은 눈금)을 옅게 깔고, 누르면 타임라인에서 그 칸을 고른다.
	import { dayName, kst, rainShort } from '$lib/format';
	import type { Slot, Timeline } from '$lib/types';
	import { rainLikely, slotIcon, tempColor } from '$lib/weather';
	import Icon from './Icon.svelte';

	let { tl, selected, onpick }: { tl: Timeline; selected: number; onpick: (i: number) => void } = $props();

	// 풍속: m/s 정수(0.5 미만은 비움). 값이 없고 강약 코드만 있는 먼 칸은 약·중·강
	const windShort = (s: Slot) =>
		s.wsd != null ? (s.wsd < 0.5 ? '' : `${Math.round(s.wsd)}m/s`) : s.wsd_code ? (['', '약', '중', '강'][s.wsd_code] ?? '') : '';

	const HOURS = [0, 3, 6, 9, 12, 15, 18, 21];
	const DAY = 86400_000;

	const nowMs = $derived(new Date(tl.now).getTime());
	const nowH = $derived(kst(nowMs).h);

	// 그 시각을 담은 칸(1시간 칸이면 정각 칸, 3시간 칸이면 그 구간)
	function slotAt(ms: number) {
		return tl.slots.findIndex((x) => {
			const t0 = new Date(x.t).getTime();
			return t0 <= ms && ms < t0 + (x.h || 1) * 3600_000;
		});
	}

	const rows = $derived(
		[-1, 0, 1, 2].map((off) => {
			const [name, sub] = dayName(nowMs + off * DAY, tl.now);
			const { date } = kst(nowMs + off * DAY);
			return {
				off,
				name,
				sub,
				cells: HOURS.map((h) => {
					const ms = Date.parse(`${date}T${String(h).padStart(2, '0')}:00:00+09:00`);
					const i = slotAt(ms);
					const s = i >= 0 ? tl.slots[i] : null;
					return {
						h,
						i,
						s,
						past: ms + 3 * 3600_000 <= nowMs,
						now: off === 0 && h <= nowH && nowH < h + 3
					};
				})
			};
		})
	);
</script>

<section aria-label="어제부터 모레까지 같은 시각 비교">
	<h2 class="h">같은 시각 비교</h2>
	<div class="grid" role="table">
		<div class="row" role="row">
			<span role="columnheader"></span>
			{#each HOURS as h (h)}
				<span class="hh" class:nowh={h <= nowH && nowH < h + 3} role="columnheader">{h}시</span>
			{/each}
		</div>
		{#each rows as r (r.off)}
			<div class="row" role="row">
				<span class="lab" class:today={r.off === 0} role="rowheader"><b>{r.name}</b><small>{r.sub}</small></span>
				{#each r.cells as c (c.h)}
					{#if c.s && c.s.tmp != null}
						{@const amt = rainShort(c.s)}
						{@const wind = windShort(c.s)}
						<button
							type="button"
							role="cell"
							class="cell"
							class:past={c.past}
							class:now={c.now}
							class:sel={c.i === selected}
							style="--tc:{tempColor(c.s.tmp)}"
							aria-label="{r.name} {c.h}시 {Math.round(c.s.tmp)}도{amt ? ` 강수량 ${amt}` : ''}{c.s.pop
								? ` 강수확률 ${c.s.pop}%`
								: ''}{wind ? ` 풍속 ${wind}` : ''}"
							onclick={() => onpick(c.i)}
						>
							<span class="top"><Icon name={slotIcon(c.s, tl.daily)} size={22} /><span class="t">{Math.round(c.s.tmp)}°</span></span>
							<span class="sub">
								<span class="rain" class:hi={rainLikely(c.s.wet, c.s.pop)}
									>{#if amt}<span>{amt}</span>{/if}{#if c.s.pop}<span>{c.s.pop}%</span>{/if}</span
								>
								{#if wind}
									<span class="wind"
										>{#if c.s.vec != null}<span class="arw" style="transform:rotate({(c.s.vec + 180) % 360}deg)"
												><Icon name="arrow" size={11} color="var(--text-3)" /></span
											>{/if}{wind}</span
									>
								{/if}
							</span>
						</button>
					{:else}
						<span class="cell empty" role="cell">–</span>
					{/if}
				{/each}
			</div>
		{/each}
	</div>
</section>

<style>
	.h {
		margin: 24px 20px 8px;
		font-size: 16px;
		font-weight: 700;
	}
	.grid {
		margin: 0 16px;
		display: grid;
		grid-template-columns: 52px repeat(8, minmax(0, 1fr));
		gap: 3px;
	}
	.row {
		display: contents;
	}
	.hh {
		text-align: center;
		font-size: 13px;
		font-weight: 500;
		color: var(--text-3);
		font-variant-numeric: tabular-nums;
	}
	.hh.nowh {
		color: var(--accent-text);
		font-weight: 700;
	}
	.lab {
		display: flex;
		flex-direction: column;
		justify-content: center;
		font-size: 14px;
		color: var(--text-2);
	}
	.lab small {
		font-size: 12px;
		color: var(--text-3);
	}
	.lab.today {
		color: var(--accent-text);
	}
	.cell {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 2px;
		min-width: 0;
		min-height: 80px;
		padding: 4px 2px;
		border: 0;
		border-radius: 10px;
		background: color-mix(in srgb, var(--tc) 18%, var(--surface));
		color: var(--text);
		font: inherit;
		cursor: pointer;
		transition: background 0.15s;
	}
	.cell:hover {
		background: color-mix(in srgb, var(--tc) 28%, var(--surface));
	}
	/* 지난 칸: 글자를 흐리지 않는다(어제 기온이 비교 기준이라 또렷해야 한다). 바탕색과 굵기만 가라앉힌다 */
	.cell.past {
		background: color-mix(in srgb, var(--tc) 8%, var(--surface));
		color: var(--text-2);
	}
	.cell.past .t {
		font-weight: 500;
	}
	.cell.sel {
		box-shadow: inset 0 0 0 2px var(--text-2);
	}
	.cell.now {
		box-shadow: inset 0 0 0 2px var(--accent);
	}
	.top,
	.sub,
	.rain,
	.wind {
		display: flex;
		align-items: center;
		justify-content: center;
	}
	.top {
		flex-direction: column;
	}
	.t {
		font-size: 16px;
		font-weight: 700;
		white-space: nowrap;
		font-variant-numeric: tabular-nums;
	}
	/* 강수량·강수확률 한 줄, 바람 한 줄 */
	.sub {
		flex-direction: column;
		max-width: 100%;
		font-size: 12px;
		font-weight: 500;
		line-height: 15px;
		white-space: nowrap;
		font-variant-numeric: tabular-nums;
		color: var(--text-3);
	}
	.rain {
		gap: 4px;
		min-height: 15px;
	}
	.rain.hi {
		color: var(--accent-text);
		font-weight: 700;
	}
	.wind {
		gap: 1px;
	}
	.arw {
		display: inline-flex;
	}
	.empty {
		cursor: default;
		background: var(--surface-2);
		color: var(--text-4);
	}
	/* 폰: 시각이 줄, 날짜가 열. 칸이 40px에서 77px로 넓어져 글자가 겹치거나 작아지지 않고,
	   "15시: 어제 8° 오늘 7° 내일 2°"처럼 같은 시각이 가로 한 줄로 읽힌다 */
	@media (max-width: 600px) {
		.grid {
			grid-auto-flow: column;
			grid-template-columns: 34px;
			grid-auto-columns: minmax(0, 1fr);
			grid-template-rows: auto repeat(8, auto);
			gap: 4px;
		}
		.hh {
			align-self: center;
			text-align: left;
		}
		.lab {
			align-items: center;
			padding-bottom: 2px;
		}
		.cell {
			min-height: 50px;
		}
		.top {
			flex-direction: row;
			gap: 3px;
		}
		.t {
			min-width: 36px;
			text-align: right;
		}
		/* 한 줄에 강수와 바람. 자리가 모자라면 뒤의 바람이 다음 줄로 밀려 가려진다(누르면 상세에 다 나온다) */
		.sub {
			flex-flow: row wrap;
			column-gap: 5px;
			height: 15px;
			overflow: hidden;
			font-size: 11px;
		}
		/* 비가 오는 칸은 양만, 안 오는 칸은 확률만 */
		.rain span + span {
			display: none;
		}
	}
	@media (max-width: 359px) {
		.t {
			min-width: 32px;
			font-size: 14px;
		}
	}
</style>
