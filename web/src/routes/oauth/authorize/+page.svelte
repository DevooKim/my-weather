<script lang="ts">
	// MCP 클라이언트(Claude 등)가 보낸 OAuth 인가 요청의 동의 화면. 서버: internal/httpapi/oauth.go
	import { api, ApiError } from '$lib/api';
	import Icon from '$lib/components/Icon.svelte';
	import { loginWithPasskey, passkeySupported } from '$lib/webauthn';
	import { onMount } from 'svelte';

	type Info = { client_name: string; redirect_host: string; signed_in: boolean };

	let info = $state<Info | null>(null);
	let fatal = $state('');
	let err = $state('');
	let busy = $state<'login' | 'approve' | 'deny' | null>(null);
	let done = $state(false);

	const params = () => new URLSearchParams(location.search);

	function msg(e: unknown, fallback: string) {
		if (e instanceof ApiError) {
			if (e.status === 401) return '이 패스키로 로그인할 수 없어요. 등록한 기기인지 확인해 주세요.';
			return e.message;
		}
		return e instanceof Error ? e.message : fallback;
	}

	async function load() {
		try {
			info = await api.oauthInfo(params().toString());
		} catch (e) {
			fatal = msg(e, '요청을 확인하지 못했어요.');
		}
	}
	onMount(load);

	async function login() {
		err = '';
		busy = 'login';
		try {
			await loginWithPasskey();
			await load();
		} catch (e) {
			err = msg(e, '로그인하지 못했어요.');
		} finally {
			busy = null;
		}
	}

	async function decide(approve: boolean) {
		err = '';
		busy = approve ? 'approve' : 'deny';
		const q = params();
		try {
			const r = await api.oauthDecide({
				client_id: q.get('client_id') ?? '',
				redirect_uri: q.get('redirect_uri') ?? '',
				response_type: q.get('response_type') ?? '',
				code_challenge: q.get('code_challenge') ?? '',
				code_challenge_method: q.get('code_challenge_method') ?? '',
				state: q.get('state') ?? '',
				resource: q.get('resource') ?? '',
				approve
			});
			done = true;
			location.replace(r.redirect);
		} catch (e) {
			if (e instanceof ApiError && e.status === 401) {
				await load(); // 세션이 끝났으면 로그인부터 다시
				err = '다시 로그인해 주세요.';
			} else {
				err = msg(e, '처리하지 못했어요.');
			}
			busy = null;
		}
	}
</script>

<svelte:head><title>연결 허용 · my-weather</title></svelte:head>

<main>
	<div class="card">
		{#if fatal}
			<h1>연결할 수 없어요</h1>
			<p class="lead" role="alert">{fatal}</p>
		{:else if !info}
			<p class="lead">확인하는 중…</p>
		{:else if done}
			<h1>앱으로 돌아가는 중…</h1>
			<p class="lead">화면이 바뀌지 않으면 이 창을 닫고 앱을 확인해 주세요.</p>
		{:else}
			<h1><b>{info.client_name}</b>에 날씨를 연결할까요?</h1>
			<ul>
				<li>날씨와 예보, 미세먼지를 읽습니다.</li>
				<li>내 즐겨찾기 장소 이름과 위치를 읽습니다.</li>
				<li>즐겨찾기나 설정을 바꾸지는 못합니다.</li>
			</ul>
			<p class="hint">허용하면 <b>{info.redirect_host}</b> 주소로 돌아갑니다. 연결은 설정에서 언제든 끊을 수 있어요.</p>
			{#if info.signed_in}
				<button type="button" class="primary" onclick={() => decide(true)} disabled={!!busy}>
					{busy === 'approve' ? '연결하는 중…' : '허용'}
				</button>
				<button type="button" class="secondary" onclick={() => decide(false)} disabled={!!busy}>
					{busy === 'deny' ? '돌아가는 중…' : '거절'}
				</button>
			{:else}
				<p class="lead">먼저 로그인해 주세요.</p>
				{#if !passkeySupported()}
					<p class="err" role="alert">이 브라우저는 패스키를 지원하지 않아요.</p>
				{/if}
				<button type="button" class="primary" onclick={login} disabled={!!busy || !passkeySupported()}>
					<Icon name="faceid" size={22} />
					{busy === 'login' ? '확인 중…' : '패스키로 로그인'}
				</button>
				<p class="hint">이 기기에 패스키가 없다면 my-weather 앱에서 먼저 기기를 등록해 주세요.</p>
			{/if}
			{#if err}<p class="err" role="alert">{err}</p>{/if}
		{/if}
	</div>
</main>

<style>
	main {
		min-height: 100dvh;
		display: flex;
		align-items: center;
		justify-content: center;
		padding: 16px;
		box-sizing: border-box;
		background: var(--page-2);
		color: var(--text);
	}
	.card {
		width: 100%;
		max-width: 400px;
		display: flex;
		flex-direction: column;
		gap: 12px;
		padding: 24px 20px;
		border-radius: 16px;
		background: var(--surface);
		box-sizing: border-box;
	}
	h1 {
		margin: 0;
		font-size: 20px;
		font-weight: 500;
		line-height: 1.4;
		overflow-wrap: anywhere;
	}
	h1 b {
		font-weight: 700;
	}
	ul {
		margin: 0;
		padding-left: 20px;
		font-size: 15px;
		color: var(--text-2);
		display: flex;
		flex-direction: column;
		gap: 4px;
	}
	.lead {
		margin: 0;
		font-size: 15px;
		color: var(--text-2);
	}
	.hint {
		margin: 0;
		font-size: 13px;
		color: var(--text-3);
		overflow-wrap: anywhere;
	}
	.primary,
	.secondary {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		min-height: 52px;
		border-radius: 12px;
		font: inherit;
		font-size: 16px;
	}
	.primary {
		border: 0;
		background: var(--btn-dark);
		color: var(--btn-dark-text);
		font-weight: 700;
	}
	.secondary {
		border: 1px solid var(--border-strong);
		background: var(--surface);
		color: var(--text);
	}
	button:disabled {
		opacity: 0.6;
	}
	.err {
		margin: 0;
		font-size: 14px;
		color: var(--danger-text);
	}
</style>
