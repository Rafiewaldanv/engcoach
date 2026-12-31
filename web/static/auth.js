// Dipakai halaman masuk, daftar, lupa password, dan reset. Hanya email yang diingat di sini;
// password disimpan oleh pengelola sandi browser.
(function () {
    const KEY = 'engcoach_emails';
    const load = () => {
        try {
            const list = JSON.parse(localStorage.getItem(KEY) || '[]');
            return Array.isArray(list) ? list.filter(e => typeof e === 'string') : [];
        } catch (_) { return []; }
    };
    const save = list => { try { localStorage.setItem(KEY, JSON.stringify(list.slice(0, 3))); } catch (_) {} };

    const googleMessages = {
        failed: 'Masuk lewat Google gagal. Coba lagi.',
        off: 'Masuk lewat Google belum diaktifkan. Pakai email dan password.',
        password: 'Email ini sudah punya akun. Masuk dengan password, atau pilih Lupa password.'
    };

    window.authPage = (mode) => ({
        loading: false, error: '', sent: false, emailed: true, done: false, show: false, emails: load(), token: '',

        init() {
            if (mode === 'reset') {
                this.token = location.hash.slice(1);
                history.replaceState(null, '', location.pathname);
            }
            const g = new URLSearchParams(location.search).get('google');
            if (g) {
                this.error = googleMessages[g] || '';
                history.replaceState(null, '', location.pathname);
            }
        },
        pick(email) {
            this.$refs.email.value = email;
            (this.$refs.password || this.$refs.email).focus();
        },
        forget(email) {
            this.emails = this.emails.filter(e => e !== email);
            save(this.emails);
        },
        remember(email) { save([email, ...load().filter(e => e !== email)]); },

        async submit(form) {
            if (this.loading) return;
            // Dibaca dari form, karena isian otomatis browser tidak selalu memicu event input.
            const email = (form.email?.value || '').trim().toLowerCase();
            const password = form.password?.value || '';
            const url = { login: 'login', register: 'register', forgot: 'forgot', reset: 'reset' }[mode];
            this.loading = true;
            this.error = '';
            try {
                const res = await fetch('/api/auth/' + url, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    credentials: 'same-origin',
                    body: JSON.stringify(mode === 'reset' ? { token: this.token, password } : { email, password })
                });
                const data = await res.json().catch(() => ({}));
                if (!res.ok) {
                    this.error = data.error || 'Permintaan gagal. Coba lagi.';
                    return;
                }
                if (data.reset) { location.href = data.reset; return; }
                if (mode === 'forgot') { this.emailed = data.emailed; this.sent = true; return; }
                const owner = data.email || email;
                this.remember(owner);
                if (window.PasswordCredential) {
                    // Menawarkan simpan sandi di Chrome dan Edge; penolakan pengguna bukan kesalahan.
                    try { await navigator.credentials.store(new PasswordCredential({ id: owner, password })); } catch (_) {}
                }
                if (mode === 'reset') { this.done = true; return; }
                location.href = '/dashboard';
            } catch (_) {
                this.error = 'Tidak bisa terhubung ke server. Periksa koneksi, lalu coba lagi.';
            } finally {
                this.loading = false;
            }
        }
    });
})();
