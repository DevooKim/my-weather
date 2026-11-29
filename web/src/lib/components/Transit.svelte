<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import type { TransitArrival, TransitStop } from '$lib/types';

	let { lat, lon }: { lat?: number; lon?: number } = $props();
	let stops = $state<TransitStop[]>([]);
	let selected = $state('');
	let arrivals = $state<TransitArrival[]>([]);
	let stopsLoading = $state(false);
	let arrivalsLoading = $state(false);
	let stopsError = $state('');
	let arrivalsError = $state('');
	let stopsRefresh = $state(0);
	let arrivalsRefresh = $state(0);
	let routeFilter = $state('');
	let searchText = $state('');
	let cityCode = $state('31020');
	let search = $state<{ cityCode: number; name: string } | null>(null);
	let shortcut = $state(false);
	const stop = $derived(stops.find((item) => `${item.cityCode}:${item.id}` === selected));
	const visible = $derived(arrivals.filter((item) => item.route.toLowerCase().includes(routeFilter.trim().toLowerCase())));

	function errorMessage(error: unknown) {
		if (error instanceof ApiError && error.status === 503) return '버스 정보를 사용할 수 없어요. 서비스 키 설정을 확인해 주세요.';
		return '버스 정보를 불러오지 못했어요. 잠시 후 다시 시도해 주세요.';
	}

	$effect(() => {
		const latitude = lat;
		const query = search;
		const direct = shortcut;
		const longitude = lon;
		stopsRefresh;
		let active = true;
		stops = [];
		selected = '';
		stopsError = '';
		if (direct) {
			stops = [{ cityCode: 31020, id: 'GGB206000567', name: 'SK플래닛', number: '07513' }];
			selected = '31020:GGB206000567';
			stopsLoading = false;
			return;
		}
		if (!query && (latitude == null || longitude == null || !Number.isFinite(latitude) || !Number.isFinite(longitude))) {
			stopsLoading = false;
			return;
		}
		stopsLoading = true;
		const request = query ? api.searchStops(query.cityCode, query.name) : api.stops(latitude!, longitude!);
		request.then((data) => {
			if (!active) return;
			stops = data.stops;
			if (stops.length) selected = `${stops[0].cityCode}:${stops[0].id}`;
		}).catch((error: unknown) => {
			if (active) stopsError = errorMessage(error);
		}).finally(() => {
			if (active) stopsLoading = false;
		});
		return () => { active = false; };
	});

	$effect(() => {
		const current = stop;
		arrivalsRefresh;
		let active = true;
		arrivals = [];
		arrivalsError = '';
		if (!current) {
			arrivalsLoading = false;
			return;
		}
		arrivalsLoading = true;
		api.arrivals(current.cityCode, current.id).then((data) => {
			if (active) arrivals = data.arrivals;
		}).catch((error: unknown) => {
			if (active) arrivalsError = errorMessage(error);
		}).finally(() => {
			if (active) arrivalsLoading = false;
		});
		return () => { active = false; };
	});
</script>

<section class="transit" aria-labelledby="transit-title">
	<div class="heading">
		<h2 id="transit-title">주변 버스</h2>
		<button type="button" onclick={() => { search = null; shortcut = false; stopsRefresh++; }} disabled={stopsLoading}>주변 정류소</button>
	</div>
	<form onsubmit={(event) => {
		event.preventDefault();
		const name = searchText.trim();
		const code = Number(cityCode);
		if (/^\d+$/.test(name) && Number.isInteger(code) && code > 0) {
			shortcut = false;
			search = { cityCode: code, name };
		}
	}}>
		<label for="transit-city">도시 코드</label>
		<input id="transit-city" type="text" inputmode="numeric" pattern="[0-9]+" required bind:value={cityCode} />
		<label for="transit-search">정류소 번호</label>
		<div class="search">
			<input id="transit-search" type="text" inputmode="numeric" pattern="[0-9]+" required bind:value={searchText} placeholder="예: 07513" />
			<button type="submit">검색</button>
		</div>
		<p>성남시 도시 코드: 31020</p>
	</form>
	<button type="button" onclick={() => { shortcut = true; search = null; }}>SK플래닛 (07513) 바로가기</button>
	{#if !search && !shortcut && (lat == null || lon == null || !Number.isFinite(lat) || !Number.isFinite(lon))}
		<p role="status">선택한 장소의 좌표가 없어 주변 정류소를 찾을 수 없어요. 정류소를 검색해 주세요.</p>
	{:else if stopsLoading}
		<p role="status">정류소를 찾는 중이에요.</p>
	{:else if stopsError}
		<p role="status">{stopsError}</p>
	{:else if !stops.length}
		<p role="status">검색된 정류소가 없어요.</p>
	{:else}
		<label for="transit-stop">정류소</label>
		<select id="transit-stop" bind:value={selected}>
			{#each stops as item (`${item.cityCode}:${item.id}`)}
				<option value={`${item.cityCode}:${item.id}`}>{item.name}{item.number ? ` (${item.number})` : ''}</option>
			{/each}
		</select>
		<div class="heading arrivals-heading">
			<label for="transit-route">노선 검색</label>
			<button type="button" onclick={() => arrivalsRefresh++} disabled={arrivalsLoading}>도착정보 새로고침</button>
		</div>
		<input id="transit-route" type="search" bind:value={routeFilter} placeholder="노선 번호" />
		<button type="button" onclick={() => routeFilter = '9007'}>9007번 보기</button>
		<div aria-live="polite" aria-busy={arrivalsLoading}>
			{#if arrivalsLoading}
				<p>도착정보를 불러오는 중이에요.</p>
			{:else if arrivalsError}
				<p>{arrivalsError}</p>
			{:else if !arrivals.length}
				<p>도착 예정 버스가 없어요.</p>
			{:else if !visible.length}
				<p>검색한 노선의 도착정보가 없어요.</p>
			{:else}
				<ul>
					{#each visible as arrival}
						<li><strong>{arrival.route}</strong><span>{arrival.seconds <= 0 ? '곧 도착' : `${Math.ceil(arrival.seconds / 60)}분 후`} · {arrival.remainingStops}정류장 전</span></li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}
</section>

<style>
	.transit { margin: 28px 0; padding: 20px; border: 1px solid var(--line); border-radius: 16px; background: var(--surface); color: var(--text); }
	.heading { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
	h2 { margin: 0; font-size: 18px; }
	label { display: block; font-size: 14px; font-weight: 700; margin: 16px 0 8px; }
	.arrivals-heading label { margin-bottom: 8px; }
	button { min-height: 44px; padding: 8px 12px; border: 1px solid var(--line-2); border-radius: 8px; background: var(--surface); color: var(--text-2); cursor: pointer; }
	button:disabled { opacity: 0.6; cursor: default; }
	select, input { width: 100%; min-height: 44px; padding: 8px 12px; border: 1px solid var(--line-2); border-radius: 8px; background: var(--surface); color: var(--text); font-size: 16px; }
	p { color: var(--text-3); font-size: 14px; line-height: 1.5; }
	ul { list-style: none; padding: 0; margin: 8px 0 0; }
	.search { display: flex; gap: 8px; }
	.search button { flex: none; }
	li { display: flex; justify-content: space-between; gap: 12px; padding: 12px 0; border-bottom: 1px solid var(--line); }
	li span { color: var(--text-2); text-align: right; }
</style>
