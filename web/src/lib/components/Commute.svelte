<script lang="ts">
	import { onMount } from 'svelte';

	interface Leg {
		line: string;
		from: string;
		to: string;
		departure: string;
		arrival: string;
		destination: string;
	}
	interface Path {
		departure: string;
		arrival: string;
		legs: Leg[];
	}

	let origin = $state('pangyo');
	let time = $state('');
	let day = $state('');
	let loading = $state(false);
	let error = $state('');
	let paths = $state<Path[] | null>(null);
	let searched = $state('');

	onMount(() => {
		time = new Intl.DateTimeFormat('en-GB', {
			timeZone: 'Asia/Seoul', hour: '2-digit', minute: '2-digit', hourCycle: 'h23'
		}).format(new Date());
	});

	async function search() {
		loading = true;
		error = '';
		paths = null;
		const params = new URLSearchParams({ origin, time: time.replace(':', ''), day });
		searched = `${origin === 'pangyo' ? '판교역' : '고속터미널역'} · ${time} 이후 · ${{ '1': '평일', '2': '토요일', '3': '공휴일' }[day as '1' | '2' | '3']}`;
		try {
			const res = await fetch(`/api/commute?${params}`);
			if (!res.ok) {
				throw new Error(res.status === 503
					? '시간표 서비스 키가 설정되지 않았어요.'
					: res.status === 429
						? '요청이 너무 많아요. 잠시 후 다시 시도해 주세요.'
						: '시간표를 불러오지 못했어요. 잠시 후 다시 시도해 주세요.');
			}
			const data: { paths: Path[] } = await res.json();
			paths = data.paths;
		} catch (e) {
			error = e instanceof TypeError ? '서버에 연결할 수 없어요. 네트워크를 확인해 주세요.' : e instanceof Error ? e.message : '시간표를 불러오지 못했어요. 잠시 후 다시 시도해 주세요.';
		} finally {
			loading = false;
		}
	}
</script>

<section class="commute" aria-labelledby="commute-title">
	<h2 id="commute-title">녹양행 지하철 시간표</h2>
	<p>시간표 기준 경로예요. 실시간 지연은 반영되지 않아요.</p>
	<p>9007번은 SK플래닛(07513)에서 타고 호남고속·신세계에 내린 뒤, 고속터미널역에 도착하는 시각을 입력해 주세요. 버스 소요 시간은 계산하지 않아요.</p>
	<form onsubmit={(e) => { e.preventDefault(); search(); }}>
		<label>출발역
			<select bind:value={origin}>
				<option value="pangyo">판교역</option>
				<option value="terminal">고속터미널역</option>
			</select>
		</label>
		<label>{origin === 'terminal' ? '고속터미널역 도착 시각' : '출발 기준 시각'} (한국시간)
			<input type="time" bind:value={time} required />
		</label>
		<label>운행 요일
			<select bind:value={day} required>
				<option value="" disabled>직접 선택</option>
				<option value="1">평일</option>
				<option value="2">토요일</option>
				<option value="3">공휴일</option>
			</select>
		</label>
		<button type="submit" disabled={loading}>시간표 조회</button>
	</form>
	<div aria-live="polite" aria-busy={loading}>
		{#if loading}<p>시간표를 불러오는 중…</p>
		{:else if error}<p>{error}</p>
		{:else if paths}
			<p>{searched}</p>
			{#if paths.length}
				<ol class="paths">
					{#each paths as path}
						<li>
							<strong>출발 {path.departure} → 녹양 도착 {path.arrival}</strong>
							<ol class="legs">
								{#each path.legs as leg, i}
									<li>
										{#if i > 0}<strong>환승 · </strong>{/if}
										{leg.line} {leg.destination}행<br />
										{leg.from} {leg.departure} 출발 → {leg.to} {leg.arrival} 도착
									</li>
								{/each}
							</ol>
						</li>
					{/each}
				</ol>
			{:else}<p>제공된 경로 중 조건에 맞는 시간표를 찾지 못했어요. 다른 열차가 없다는 뜻은 아니에요.</p>{/if}
		{/if}
	</div>
</section>

<style>
	.commute { margin: 24px 16px; }
	h2 { font-size: 1.1rem; }
	p { color: var(--text-2); line-height: 1.5; }
	form { display: flex; flex-wrap: wrap; align-items: end; gap: 8px; }
	label { display: grid; gap: 4px; font-size: .85rem; }
	input, select, button { font: inherit; padding: 8px; border: 1px solid var(--border-strong); border-radius: 8px; max-width: 100%; }
	.paths { padding-left: 1.5em; }
	.paths > li { margin: 16px 0; }
	.legs { padding-left: 1.25em; }
	.legs li { margin: 8px 0; line-height: 1.5; }
</style>
