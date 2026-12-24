<script lang="ts">
	// 1A(큰 현재 날씨) → 한 줄 머리. 장소·설정 줄은 늘 화면 위에 붙어 있고, 나머지는 그 밑으로 밀려 올라가며 사라진다.
	import { app } from '$lib/app.svelte';
	import { deg, shortFull, summaryLines } from '$lib/format';
	import { heroText } from '$lib/hero';
	import type { Scene } from '$lib/scene';
	import Icon from './Icon.svelte';
	import WeatherCanvas from './WeatherCanvas.svelte';
	import { onMount } from 'svelte';

	let {
		full,
		bar,
		scene,
		onplace,
		onsettings
	}: {
		full: number;
		bar: number;
		scene: Scene;
		onplace: () => void;
		onsettings: () => void;
	} = $props();

	const tl = $derived(app.timeline);
	const ht = $derived(heroText(tl));
	const lines = $derived(summaryLines(tl?.summary.text));

	const placeLabel = $derived.by(() => {
		const p = app.place;
		if (!p) return '장소 고르기';
		const sf = shortFull(p.full, '');
		if (!sf) return p.name || `격자 ${p.nx},${p.ny}`;
		return sf.endsWith(p.name) ? sf : `${p.name} · ${sf}`;
	});

	// 접힘 정도 p (0 = 1A, 1 = 한 줄). 높이는 바꾸지 않는다: 머리는 position: sticky로 스크롤과 함께
	// 브라우저가 직접 밀어 올리고(합성 단계라 손가락을 그대로 따라간다), JS는 투명도용 CSS 변수만 바꾼다.
	let el: HTMLElement | undefined = $state();
	/** 큰 기온이 장소 줄 밑으로 들어가면, 그 줄에 지금 날씨를 붙인다 */
	let collapsed = $state(false);
	const barLabel = $derived(
		collapsed && app.place && ht.tmp != null ? `${app.place.name || placeLabel} · ${deg(ht.tmp)} ${ht.short}` : placeLabel
	);
	onMount(() => {
		let raf = 0;
		const upd = () => {
			raf = 0;
			if (!el) return;
			const p = Math.min(1, Math.max(0, window.scrollY / Math.max(1, full - bar)));
			el.style.setProperty('--p', p.toFixed(3));
			collapsed = p > 0.25;
		};
		const onScroll = () => {
			if (!raf) raf = requestAnimationFrame(upd);
		};
		upd();
		window.addEventListener('scroll', onScroll, { passive: true });
		window.addEventListener('resize', onScroll);
		return () => {
			window.removeEventListener('scroll', onScroll);
			window.removeEventListener('resize', onScroll);
			if (raf) cancelAnimationFrame(raf);
		};
	});
</script>

<header
	class="hero"
	bind:this={el}
	style="height:calc({full}px + env(safe-area-inset-top) + var(--pwa-top)); top:calc({bar - full}px)"
>
	<!-- 배경은 머리 높이(full + 상태바 + PWA 여백)보다 넉넉히: 모자라면 아래에 머리 바탕색 띠가 보인다 -->
	<WeatherCanvas {scene} height={full + 120} />
	<div class="inner">
		<div class="top" style="height:{bar}px">
			<button type="button" class="place" onclick={onplace} aria-haspopup="dialog" aria-label="장소 바꾸기. 지금 {barLabel}">
				<span class="ell">{barLabel}</span><Icon name="chevron-down" size={18} />
			</button>
			<button type="button" class="icon-btn" aria-label="설정" onclick={onsettings}><Icon name="gear" size={22} /></button>
		</div>
		{#if tl}
			<div class="big">
				<span class="temp">{deg(ht.tmp)}</span>
				<span class="desc">{ht.desc}</span>
				{#if ht.range}<span class="range">{ht.range}</span>{/if}
			</div>
			<div class="sum">
				{#each lines as l, i (i)}<p>{l}</p>{/each}
			</div>
		{:else}
			<div class="big">
				<span class="desc"
					>{app.error ? '날씨를 불러오지 못했어요' : app.place ? '불러오는 중…' : '장소를 골라 주세요'}</span
				>
			</div>
		{/if}
	</div>
</header>

<style>
	.hero {
		--p: 0;
		position: sticky;
		left: 0;
		right: 0;
		z-index: 10;
		/* hidden이 아니라 clip: hidden이면 이 상자가 스크롤 상자가 되어 안쪽 .top이 화면에 붙지 못한다 */
		overflow: clip;
		color: #fff;
		background: #2b3440;
		font-family: var(--font-motion);
	}
	/* 비·눈 알갱이가 글자와 같은 흰색이라, 글자가 있는 왼쪽은 옅게. 한 줄 머리가 되면 거의 가라앉힌다 */
	.hero :global(canvas) {
		-webkit-mask-image: linear-gradient(to right, rgba(0, 0, 0, 0.3) 25%, #000 65%);
		mask-image: linear-gradient(to right, rgba(0, 0, 0, 0.3) 25%, #000 65%);
		opacity: calc(1 - var(--p) * 0.85);
	}
	.inner {
		position: relative;
		height: 100%;
		max-width: 720px;
		margin: 0 auto;
		/* 아래 여백은 .sum에 둔다: 여기 두면 다 접혔을 때 .top이 그만큼 위로 밀려 잘린다 */
		padding: calc(env(safe-area-inset-top) + var(--pwa-top)) 12px 0 20px;
		display: flex;
		flex-direction: column;
	}
	.top {
		position: sticky;
		top: calc(env(safe-area-inset-top) + var(--pwa-top));
		z-index: 1;
		flex: none;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
	}
	.place {
		display: flex;
		align-items: center;
		gap: 4px;
		min-height: 44px;
		min-width: 0;
		padding: 0;
		background: none;
		border: 0;
		color: #fff;
		font: inherit;
		font-size: 17px;
		font-weight: 600;
		text-align: left;
	}
	.place :global(svg) {
		flex: none;
	}
	.ell {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.icon-btn {
		width: 44px;
		height: 44px;
		flex: none;
		display: flex;
		align-items: center;
		justify-content: center;
		background: none;
		border: 0;
		color: #fff;
	}
	.big {
		display: flex;
		flex-direction: column;
		justify-content: center;
		gap: 4px;
		flex-grow: 1;
		/* 장소 줄 밑으로 들어가기 전에 사라진다 */
		opacity: clamp(0, calc(1 - var(--p) * 3.2), 1);
	}
	.temp {
		font-size: 96px;
		font-weight: 700;
		line-height: 1;
		letter-spacing: -2px;
	}
	.desc {
		font-size: 18px;
		font-weight: 600;
	}
	.range {
		font-size: 16px;
		font-weight: 500;
	}
	/* 요약은 장소 줄에 닿을 때까지 읽힌다 */
	.sum {
		flex: none;
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding-bottom: 20px;
		font-size: 16px;
		opacity: clamp(0, calc((0.85 - var(--p)) * 5), 1);
	}
	.sum p {
		margin: 0;
	}
</style>
