<script lang="ts">
	let station = $state('');
	let line = $state('1');
	let loading = $state(false);
	let error = $state('');
	let arrivals = $state<{ direction: string; destination: string; message: string; detail: string }[] | null>(null);
	let request = 0;

	async function search() {
		const id = ++request;
		loading = true;
		error = '';
		arrivals = null;
		try {
			const params = new URLSearchParams({ station: station.trim().replace(/역$/, ''), line });
			const res = await fetch(`/api/transit/subway?${params}`);
			if (!res.ok) throw new Error(res.status === 503 ? '지하철 API 키가 설정되지 않았어요.' : '지하철 정보를 가져오지 못했어요.');
			const data = await res.json();
			if (id === request) arrivals = data.arrivals;
		} catch (e) {
			if (id === request) error = e instanceof Error ? e.message : '지하철 정보를 가져오지 못했어요.';
		} finally {
			if (id === request) loading = false;
		}
	}
</script>

<section class="subway" aria-label="지하철 도착정보">
	<h2>지하철 도착정보</h2>
	<form onsubmit={(e) => { e.preventDefault(); search(); }}>
		<label>호선 <select bind:value={line}><option value="1">1호선</option><option value="7">7호선</option></select></label>
		<label>역 이름 <input bind:value={station} placeholder="예: 가산디지털단지" required maxlength="30" /></label>
		<button type="submit" disabled={loading}>조회</button>
	</form>
	{#if loading}<p role="status">불러오는 중…</p>
	{:else if error}<p role="status">{error}</p>
	{:else if arrivals}
		{#if arrivals.length}
			<ul>{#each arrivals as a}<li><strong>{a.direction} · {a.destination}행</strong> {a.message} {a.detail}</li>{/each}</ul>
		{:else}<p role="status">도착 정보가 없어요. 역 이름과 호선을 확인해 주세요.</p>{/if}
	{/if}
</section>

<style>
	.subway { margin: 24px 16px; }
	h2 { font-size: 1.1rem; }
	form { display: flex; flex-wrap: wrap; align-items: end; gap: 8px; }
	label { display: grid; gap: 4px; font-size: .85rem; }
	input, select, button { font: inherit; padding: 8px; border: 1px solid var(--border, #ccc); border-radius: 8px; }
	input { width: 12em; max-width: 100%; }
	ul { padding-left: 1.2em; }
	li { margin: 8px 0; }
</style>
