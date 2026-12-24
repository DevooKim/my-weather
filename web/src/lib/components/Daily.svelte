<script lang="ts">
	import { dailyWord, dayName, deg } from '$lib/format';
	import type { Timeline } from '$lib/types';
	import { iconFor, rainLikely, tempColor } from '$lib/weather';
	import Icon from './Icon.svelte';

	let { tl, onpick }: { tl: Timeline; onpick: (date: string) => void } = $props();

	const days = $derived(tl.daily ?? []);
	const lo = $derived(Math.floor(Math.min(...days.map((d) => d.tmin ?? Infinity))));
	const hi = $derived(Math.ceil(Math.max(...days.map((d) => d.tmax ?? -Infinity))));
	const pct = (v: number) => ((v - lo) / Math.max(1, hi - lo)) * 100;
</script>

{#if days.length}
	<h2 class="h">일별 <small>누르면 그날 시간별로 보여요</small></h2>
	<ul class="list">
		{#each days as d (d.date)}
			{@const [name, sub] = dayName(d.date + 'T12:00:00+09:00', tl.now)}
			<li>
				<button
					type="button"
					class="row"
					class:today={d.label === '오늘'}
					onclick={() => onpick(d.date)}
					aria-label="{name} {sub} {dailyWord(d)} 최저 {deg(d.tmin)} 최고 {deg(d.tmax)}{d.pop_max != null
						? ` 강수확률 ${d.pop_max}%`
						: ''}. 타임라인에서 보기"
				>
					<span class="label"><b>{name}</b><small>{sub}</small></span>
					<span class="icon"><Icon name={iconFor(d, true)} size={26} /></span>
					<span class="pop" class:hi={rainLikely(d.wet, d.pop_max)}>{d.pop_max ? `${d.pop_max}%` : ''}</span>
					<span class="min">{deg(d.tmin)}</span>
					<span class="bar">
						{#if d.tmin != null && d.tmax != null}
							<span
								class="fill"
								style="left:{pct(d.tmin)}%;width:{Math.max(2, pct(d.tmax) - pct(d.tmin))}%;background:linear-gradient(to right, {tempColor(
									d.tmin
								)}, {tempColor(d.tmax)})"
							></span>
						{/if}
					</span>
					<span class="max">{deg(d.tmax)}</span>
				</button>
			</li>
		{/each}
	</ul>
{/if}

<style>
	.h {
		margin: 24px 20px 8px;
		font-size: 16px;
		font-weight: 700;
	}
	.h small {
		margin-left: 4px;
		font-size: 12px;
		font-weight: 500;
		color: var(--text-3);
	}
	.list {
		list-style: none;
		margin: 0 16px;
		padding: 0;
	}
	.row {
		width: 100%;
		min-height: 52px;
		padding: 0 8px;
		display: flex;
		align-items: center;
		gap: 8px;
		background: none;
		border: 0;
		border-top: 1px solid var(--line);
		font: inherit;
		color: var(--text);
		text-align: left;
		cursor: pointer;
	}
	li:first-child .row {
		border-top-color: transparent;
	}
	.row.today {
		background: var(--tl-sel);
		border-radius: 14px;
		border-top-color: transparent;
	}
	li:has(.today) + li .row {
		border-top-color: transparent;
	}
	.label {
		width: 56px;
		display: flex;
		flex-direction: column;
		font-size: 15px;
		flex: none;
	}
	.label b {
		font-weight: 600;
	}
	.label small {
		font-size: 12px;
		color: var(--text-3);
	}
	.today b {
		font-weight: 700;
		color: var(--accent-text);
	}
	.icon {
		display: flex;
		flex: none;
	}
	.pop {
		width: 38px;
		font-size: 13px;
		color: var(--text-3);
		text-align: right;
		flex: none;
	}
	.pop.hi {
		color: var(--accent-text);
		font-weight: 700;
	}
	.min,
	.max {
		width: 38px;
		font-size: 16px;
		font-variant-numeric: tabular-nums;
		text-align: right;
		flex: none;
	}
	.min {
		color: var(--text-3);
	}
	.max {
		font-weight: 700;
	}
	.bar {
		flex-grow: 1;
		position: relative;
		height: 6px;
		border-radius: 3px;
		background: color-mix(in srgb, var(--line) 70%, transparent);
	}
	.fill {
		position: absolute;
		top: 0;
		bottom: 0;
		border-radius: 3px;
	}
</style>
