window.getTimeBasedGreeting = function () {
    const hour = new Date().getHours();
    if (hour < 12) return 'Good morning';
    if (hour < 18) return 'Good afternoon';
    return 'Good evening';
};
(function () {
    const SpeechRecognitionAPI = window.SpeechRecognition || window.webkitSpeechRecognition;
    const isSpeechSupported = Boolean(SpeechRecognitionAPI);
    let activeRecognition = null;

    function showToast(message) {
        const existing = document.getElementById('engcoach-voice-toast');
        if (existing) existing.remove();

        const toast = document.createElement('div');
        toast.id = 'engcoach-voice-toast';
        toast.className = 'engcoach-toast';
        toast.textContent = message;
        document.body.appendChild(toast);

        setTimeout(() => {
            toast.style.opacity = '0';
            setTimeout(() => toast.remove(), 250);
        }, 3500);
    }

    // Pilih voice en-US paling natural yang tersedia di browser
    function getBestEnglishVoice(lang) {
        if (!('speechSynthesis' in window)) return null;
        const voices = window.speechSynthesis.getVoices();
        if (!voices || voices.length === 0) return null;

        const targetLang = (lang || 'en-US').toLowerCase();
        const exactVoices = voices.filter(v => v.lang.toLowerCase() === targetLang);
        const pool = exactVoices.length > 0
            ? exactVoices
            : voices.filter(v => v.lang.toLowerCase().startsWith('en'));

        const preferredKeywords = ['Natural', 'Google US English', 'Aria', 'Jenny', 'Guy', 'Samantha', 'Microsoft'];
        for (const kw of preferredKeywords) {
            const match = pool.find(v => v.name.includes(kw));
            if (match) return match;
        }
        return pool[0] || null;
    }

    if ('speechSynthesis' in window) {
        window.speechSynthesis.onvoiceschanged = () => {
            window.speechSynthesis.getVoices();
        };
    }

    // STT: Mulai mendengarkan suara user
    window.startListening = function (onResult, onStateChange) {
        if (!isSpeechSupported) {
            showToast('Browser ini belum mendukung Speech Recognition. Gunakan Chrome atau Edge.');
            if (typeof onStateChange === 'function') onStateChange(false);
            return false;
        }

        if (activeRecognition) {
            window.stopListening();
        }

        const recognition = new SpeechRecognitionAPI();
        recognition.lang = 'en-US';
        recognition.continuous = false;
        recognition.interimResults = true;

        recognition.onstart = () => {
            if (typeof onStateChange === 'function') onStateChange(true);
        };

        recognition.onresult = (event) => {
            let finalTranscript = '';
            let interimTranscript = '';

            for (let i = event.resultIndex; i < event.results.length; i++) {
                const text = event.results[i][0].transcript;
                if (event.results[i].isFinal) {
                    finalTranscript += text;
                } else {
                    interimTranscript += text;
                }
            }

            if (finalTranscript && typeof onResult === 'function') {
                onResult(finalTranscript.trim(), true);
            } else if (interimTranscript && typeof onResult === 'function') {
                onResult(interimTranscript.trim(), false);
            }
        };

        recognition.onerror = (event) => {
            if (event.error === 'not-allowed') {
                showToast('Izin mikrofon ditolak. Aktifkan izin mic di pengaturan browser.');
            } else if (event.error !== 'aborted' && event.error !== 'no-speech') {
                showToast('Gagal menangkap suara: ' + event.error);
            }
            if (typeof onStateChange === 'function') onStateChange(false);
            activeRecognition = null;
        };

        recognition.onend = () => {
            if (typeof onStateChange === 'function') onStateChange(false);
            activeRecognition = null;
        };

        activeRecognition = recognition;
        recognition.start();
        return true;
    };

    // STT: Hentikan perekaman suara
    window.stopListening = function () {
        if (activeRecognition) {
            try {
                activeRecognition.stop();
            } catch (_) {}
            activeRecognition = null;
        }
    };

    // TTS: Bacakan teks dengan suara en-US terbaik
    // text boleh berupa daftar kalimat: Chrome memotong ucapan panjang setelah sekitar 15 detik
    window.speak = function (text, lang = 'en-US', rate = 0.96) {
        if (!text) return;
        if (!('speechSynthesis' in window)) {
            showToast('Browser ini tidak mendukung Text-to-Speech.');
            return;
        }

        window.speechSynthesis.cancel();
        const bestVoice = getBestEnglishVoice(lang);
        for (const part of [].concat(text)) {
            const utterance = new SpeechSynthesisUtterance(part);
            utterance.lang = lang;
            utterance.rate = rate;
            utterance.pitch = 1.0;
            if (bestVoice) {
                utterance.voice = bestVoice;
            }
            window.speechSynthesis.speak(utterance);
        }
    };

    // TTS: Hentikan suara yang sedang dibacakan
    window.stopSpeaking = function () {
        if ('speechSynthesis' in window) {
            window.speechSynthesis.cancel();
        }
    };

    // Dictionary Lookup Helper (dipakai oleh dictionary.html)
    window.lookupWord = async function (word) {
        const clean = (word || '').trim();
        if (!clean) {
            throw new Error('Masukkan kata terlebih dahulu.');
        }

        const res = await fetch('/api/dictionary?q=' + encodeURIComponent(clean), {
            credentials: 'same-origin'
        });
        const data = await res.json().catch(() => ({}));

        if (!res.ok) {
            throw new Error(data.error || 'Kata tidak ditemukan.');
        }
        return data;
    };

    window.isSpeechSupported = isSpeechSupported;
    window.showVoiceToast = showToast;
})();

// ============================================================================
// Speaking Scorer: MediaRecorder + SpeechRecognition + Web Audio Waveform
// ============================================================================
window.startRecordingWithTimer = function (prepSec, speakSec, onTranscript, hooks = {}) {
    let phase = 'prep';
    let secondsLeft = prepSec;
    let timerId = null;
    let mediaRecorder = null;
    let mediaStream = null;
    let recognition = null;
    let audioCtx = null;
    let analyser = null;
    let rafId = null;
    let finalTranscript = '';
    let isRecording = false;

    const emitTick = () => {
        if (typeof hooks.onTick === 'function') hooks.onTick(phase, secondsLeft);
    };

    const stopWaveform = () => {
        if (rafId) cancelAnimationFrame(rafId);
        rafId = null;
        if (typeof hooks.onWave === 'function') {
            hooks.onWave([8, 12, 18, 10, 22, 14, 10, 20, 14, 16, 10, 8]);
        }
    };

    const startWaveform = (stream) => {
        try {
            const AudioContext = window.AudioContext || window.webkitAudioContext;
            audioCtx = new AudioContext();
            const source = audioCtx.createMediaStreamSource(stream);
            analyser = audioCtx.createAnalyser();
            analyser.fftSize = 64;
            source.connect(analyser);

            const dataArray = new Uint8Array(analyser.frequencyBinCount);
            const render = () => {
                if (!isRecording) return;
                analyser.getByteFrequencyData(dataArray);
                const bars = [];
                for (let i = 0; i < 12; i++) {
                    const val = dataArray[i * 2] || 0;
                    bars.push(Math.max(6, Math.min(30, Math.round((val / 255) * 30))));
                }
                if (typeof hooks.onWave === 'function') hooks.onWave(bars);
                rafId = requestAnimationFrame(render);
            };
            render();
        } catch (_) {}
    };

    const stopRecording = () => {
        isRecording = false;
        if (typeof hooks.onRecordingChange === 'function') hooks.onRecordingChange(false);
        stopWaveform();

        if (recognition) {
            try { recognition.stop(); } catch (_) {}
            recognition = null;
        }
        if (mediaRecorder && mediaRecorder.state !== 'inactive') {
            try { mediaRecorder.stop(); } catch (_) {}
        }
        if (mediaStream) {
            mediaStream.getTracks().forEach((t) => t.stop());
            mediaStream = null;
        }
        if (audioCtx) {
            try { audioCtx.close(); } catch (_) {}
            audioCtx = null;
        }
    };

    const startRecording = async () => {
        if (isRecording) return;
        phase = 'speaking';
        if (secondsLeft <= 0 || secondsLeft > speakSec) {
            secondsLeft = speakSec;
        }
        emitTick();

        try {
            if (navigator.mediaDevices && navigator.mediaDevices.getUserMedia) {
                mediaStream = await navigator.mediaDevices.getUserMedia({ audio: true });
                mediaRecorder = new MediaRecorder(mediaStream);
                mediaRecorder.start();
                startWaveform(mediaStream);
            }
        } catch (err) {
            if (typeof hooks.onError === 'function') {
                hooks.onError('Izin mikrofon ditolak atau tidak tersedia: ' + err.message);
            }
            return;
        }

        const SpeechRecognition = window.SpeechRecognition || window.webkitSpeechRecognition;
        if (SpeechRecognition) {
            recognition = new SpeechRecognition();
            recognition.lang = 'en-US';
            recognition.continuous = true;
            recognition.interimResults = true;

            recognition.onresult = (event) => {
                let interim = '';
                for (let i = event.resultIndex; i < event.results.length; i++) {
                    const piece = event.results[i][0].transcript;
                    if (event.results[i].isFinal) {
                        finalTranscript += (finalTranscript ? ' ' : '') + piece.trim();
                    } else {
                        interim += piece;
                    }
                }
                const combined = (finalTranscript + (interim ? ' ' + interim : '')).trim();
                if (typeof onTranscript === 'function') onTranscript(combined);
            };

            recognition.onerror = (e) => {
                if (e.error !== 'no-speech' && typeof hooks.onError === 'function') {
                    hooks.onError('Speech recognition notice: ' + e.error);
                }
            };

            recognition.onend = () => {
                if (isRecording && recognition) {
                    try { recognition.start(); } catch (_) {}
                }
            };

            try { recognition.start(); } catch (_) {}
        } else if (typeof hooks.onError === 'function') {
            hooks.onError('Browser tidak mendukung Web Speech API otomatis; gunakan Chrome/Edge atau ketik transkrip manual.');
        }

        isRecording = true;
        if (typeof hooks.onRecordingChange === 'function') hooks.onRecordingChange(true);
    };

    const startPrep = () => {
        if (timerId) clearInterval(timerId);
        phase = 'prep';
        secondsLeft = prepSec;
        emitTick();

        timerId = setInterval(() => {
            if (secondsLeft > 1) {
                secondsLeft--;
                emitTick();
            } else if (phase === 'prep') {
                secondsLeft = speakSec;
                startRecording();
            } else if (phase === 'speaking') {
                secondsLeft = 0;
                phase = 'done';
                emitTick();
                stopRecording();
                clearInterval(timerId);
            }
        }, 1000);
    };

    const skipPrepAndRecord = () => {
        secondsLeft = speakSec;
        startRecording();
    };

    const reset = () => {
        if (timerId) clearInterval(timerId);
        stopRecording();
        finalTranscript = '';
        phase = 'prep';
        secondsLeft = prepSec;
        emitTick();
    };

    return {
        startPrep,
        startRecording,
        stopRecording,
        skipPrepAndRecord,
        reset
    };
};

// ============================================================================
// Global Profile, Active Nav Sync, Responsive Greeting & Computed Dark Mapper
// ============================================================================
window.__engcoachLastUser = null;
window.__engcoachLastStats = null;

window.applyDarkModeTheme = function (enabled) {
    const isDark = !!enabled;
    try {
        localStorage.setItem('engcoach_dark_mode', isDark ? '1' : '0');
    } catch (_) {}

    if (isDark) {
        document.documentElement.classList.add('dark');
    } else {
        document.documentElement.classList.remove('dark');
    }

    try {
        const cached = JSON.parse(sessionStorage.getItem('engcoach_profile_cache') || '{}');
        if (cached.user) {
            cached.user.dark_mode_enabled = isDark;
            sessionStorage.setItem('engcoach_profile_cache', JSON.stringify(cached));
        }
    } catch (_) {}

    if (window.sanitizeLightSurfacesForDarkMode) {
        window.sanitizeLightSurfacesForDarkMode();
    }
};

(function syncDarkModeOnBoot() {
    try {
        const saved = localStorage.getItem('engcoach_dark_mode');
        if (saved === '1') {
            document.documentElement.classList.add('dark');
        } else if (saved === '0') {
            document.documentElement.classList.remove('dark');
        }
    } catch (_) {}
})();

// Pastikan tombol aktif di Sidebar Desktop & Bottom Nav Mobile selalu sesuai URL aktif
window.syncActiveNavigation = function () {
    const path = window.location.pathname || '/';
    const navLinks = document.querySelectorAll('aside a[href], nav a[href]');

    navLinks.forEach((link) => {
        const href = link.getAttribute('href');
        if (!href || !href.startsWith('/')) return;

        // Kecualikan logo brand EngCoach di pojok kiri atas sidebar & avatar header
        const text = (link.textContent || '').trim();
        const isBrandLogo = /EngCoach/i.test(text) || /IELTS\s*&\s*TOEFL\s*AI/i.test(text);
        if (isBrandLogo) {
            link.removeAttribute('data-nav-active');
            link.setAttribute('data-brand-logo', 'true');
            return;
        }

        if (link.hasAttribute('data-user-avatar') || (!link.closest('aside') && !link.closest('nav'))) {
            return;
        }

        const isActive =
            (href === '/dashboard' && (path === '/' || path === '/dashboard')) ||
            (href !== '/dashboard' && (path === href || path.startsWith(href + '/')));

        link.setAttribute('data-nav-active', isActive ? 'true' : 'false');
    });
};

// Deteksi semua permukaan terang via getComputedStyle agar tidak ada kotak putih tersisa
window.sanitizeLightSurfacesForDarkMode = function () {
    const isDark = document.documentElement.classList.contains('dark');
    if (!isDark) {
        document.querySelectorAll('[data-dm]').forEach((el) => el.removeAttribute('data-dm'));
        return;
    }

    const candidates = document.querySelectorAll('div, section, article, aside, header, nav, form, ul, li, span, a, button');
    candidates.forEach((el) => {
        if (el.hasAttribute('data-dm')) return;
        // Lewati link nav yang sudah dikontrol syncActiveNavigation
        if (el.matches('aside a[href], nav a[href]')) return;
        // Lewati elemen dalam banner gradient amber/indigo
        if (el.closest('[class*="from-[#F59E0B]"]') || el.closest('[class*="from-[#4F46E5]"]')) return;

        const cs = window.getComputedStyle(el);
        const bg = cs.backgroundColor;
        if (!bg || bg === 'transparent' || bg === 'rgba(0, 0, 0, 0)') return;

        const m = bg.match(/rgba?\((\d+),\s*(\d+),\s*(\d+)(?:,\s*([\d.]+))?\)/);
        if (!m) return;

        const r = Number(m[1]);
        const g = Number(m[2]);
        const b = Number(m[3]);
        const a = m[4] !== undefined ? Number(m[4]) : 1;
        if (a < 0.15) return;

        // Hanya ubah warna permukaan terang (luminance tinggi)
        const isVeryLight = (r > 218 && g > 218 && b > 218);
        if (!isVeryLight) return;

        // Klasifikasikan tint warna terang ke token Stitch Dark Mode
        if (g > r + 10 && g > b + 5) {
            // Mint / Hijau muda (mis. 12-day streak banner) -> Emerald gelap
            el.setAttribute('data-dm', 'emerald');
        } else if (r > b + 20 && g > b + 12) {
            // Krem / Kuning muda (mis. IELTS Target pill) -> Amber gelap
            el.setAttribute('data-dm', 'amber');
        } else if (r > g + 14 && r > b + 10) {
            // Pink / Rose muda -> Burgundy gelap
            el.setAttribute('data-dm', 'rose');
        } else if (b > r + 10 && b > g + 8) {
            // Lavender / Indigo muda (mis. pill aktif / chip) -> Indigo gelap
            el.setAttribute('data-dm', 'indigo');
        } else {
            // Putih / Abu-abu sangat muda -> Card (#151D2E) atau Elevated (#1C2538)
            const hasCardAncestor = !!el.parentElement && !!el.parentElement.closest('[data-dm="card"], .bg-white');
            el.setAttribute('data-dm', hasCardAncestor ? 'elevated' : 'card');
        }
    });
};

window.syncGlobalUserProfileUI = async function (prefetchedUser = null, prefetchedStats = null) {
    try {
        let user = prefetchedUser;
        let stats = prefetchedStats;

        if (!user) {
            const cached = sessionStorage.getItem('engcoach_profile_cache');
            if (cached) {
                const parsed = JSON.parse(cached);
                applyProfileToDOM(parsed.user, parsed.stats, true);
            }

            const res = await fetch('/api/profile', {
                credentials: 'same-origin',
                cache: 'no-store'
            });
            if (!res.ok) return;
            const data = await res.json();
            user = data.user;
            stats = data.stats;

            const localPref = localStorage.getItem('engcoach_dark_mode');
            if (user && (localPref === '1' || localPref === '0')) {
                user.dark_mode_enabled = (localPref === '1');
            }

            sessionStorage.setItem('engcoach_profile_cache', JSON.stringify({ user, stats }));
        } else {
            const prev = JSON.parse(sessionStorage.getItem('engcoach_profile_cache') || '{}');
            sessionStorage.setItem('engcoach_profile_cache', JSON.stringify({
                user,
                stats: stats || prev.stats || null
            }));
        }

        applyProfileToDOM(user, stats, false);
    } catch (_) {}
};

function applyProfileToDOM(user, stats, skipThemeSync = false) {
    if (!user) return;
    window.__engcoachLastUser = user;
    if (stats) window.__engcoachLastStats = stats;

    if (!skipThemeSync && typeof user.dark_mode_enabled === 'boolean') {
        window.applyDarkModeTheme(user.dark_mode_enabled);
    }

    const fullName = (user.name && user.name.trim()) ? user.name.trim() : (user.email ? user.email.split('@')[0] : 'Learner');
    const firstName = fullName.split(/\s+/)[0] || fullName;
    const isMobile = window.innerWidth < 768;
    const shownName = isMobile ? firstName : fullName;
    const initial = fullName.charAt(0).toUpperCase();

    const greetingEl = document.querySelector('[data-user-greeting]') ||
        Array.from(document.querySelectorAll('h1, h2')).find((el) => /Good (morning|afternoon|evening|day)/i.test(el.textContent));

    if (greetingEl) {
        greetingEl.classList.remove('max-w-[210px]');
        greetingEl.classList.add('truncate', 'max-w-[230px]', 'sm:max-w-md', 'lg:max-w-2xl');
        const txt = greetingEl.textContent.trim();
        const prefixMatch = txt.match(/^(Good (?:morning|afternoon|evening|day)),?/i);
        const prefix = prefixMatch ? prefixMatch[1] : 'Welcome back';
        greetingEl.textContent = `${prefix}, ${shownName}`;
    }

    const avatarTargets = document.querySelectorAll('a[href="/profile"], [data-user-avatar]');
    avatarTargets.forEach((el) => {
        const isSidebarNavLink = el.closest('aside') || el.closest('nav');
        if (isSidebarNavLink && !el.hasAttribute('data-user-avatar')) return;

        el.classList.add('overflow-hidden', 'shrink-0', 'w-9', 'h-9', 'sm:w-10', 'sm:h-10', 'rounded-full', 'inline-flex', 'items-center', 'justify-center');
        if (user.avatar_url && user.avatar_url.trim() !== '') {
            el.textContent = '';
            const avatarImg = document.createElement('img');
            avatarImg.src = user.avatar_url;
            avatarImg.alt = fullName;
            avatarImg.className = 'w-full h-full object-cover rounded-full';
            el.appendChild(avatarImg);
        } else {
            el.textContent = initial;
        }
    });

    if (stats && typeof stats.streak_days === 'number') {
        const streakBadge = Array.from(document.querySelectorAll('span, div, a')).find(
            (el) => el.children.length === 0 && /^🔥\s*\d+/.test(el.textContent.trim())
        );
        if (streakBadge) {
            streakBadge.textContent = `🔥 ${stats.streak_days}`;
        }
    }
}

let sanitizeQueued = false;
function scheduleSanitize() {
    if (sanitizeQueued) return;
    sanitizeQueued = true;
    requestAnimationFrame(() => {
        sanitizeQueued = false;
        window.sanitizeLightSurfacesForDarkMode();
    });
}

document.addEventListener('DOMContentLoaded', () => {
    window.syncActiveNavigation();
    window.sanitizeLightSurfacesForDarkMode();
    window.syncGlobalUserProfileUI();

    const observer = new MutationObserver(() => {
        scheduleSanitize();
    });
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] });
    observer.observe(document.body, { childList: true, subtree: true });
});

window.addEventListener('resize', () => {
    if (window.__engcoachLastUser) {
        applyProfileToDOM(window.__engcoachLastUser, window.__engcoachLastStats, true);
    }
});

// ============================================================================
// Active Chat Session Timer & Mobile Session Summary Drawer
// ============================================================================
(function setupEngCoachChatTimer() {
    const STORAGE_KEY = 'engcoach_chat_session_v3';
    const STALE_LIMIT_MS = 30 * 60 * 1000;

    try {
        sessionStorage.removeItem('engcoach_chat_start_time');
        sessionStorage.removeItem('engcoach_chat_session_v2');
    } catch (_) {}

    function defaultState() {
        return {
            isRunning: false,
            accumulatedMs: 0,
            lastActiveAt: Date.now()
        };
    }

    function loadState() {
        const now = Date.now();
        try {
            const raw = sessionStorage.getItem(STORAGE_KEY);
            if (raw) {
                const parsed = JSON.parse(raw);
                const acc = Number(parsed.accumulatedMs) || 0;
                const lastActive = Number(parsed.lastActiveAt) || now;
                const running = !!parsed.isRunning;

                if (now - lastActive <= STALE_LIMIT_MS && acc >= 0 && acc < 6 * 3600 * 1000) {
                    return {
                        isRunning: running,
                        accumulatedMs: acc,
                        lastActiveAt: now
                    };
                }
            }
        } catch (_) {}
        return defaultState();
    }

    function saveState(s) {
        try {
            sessionStorage.setItem(STORAGE_KEY, JSON.stringify(s));
        } catch (_) {}
    }

    let state = loadState();
    let lastTick = Date.now();
    let mobileDrawerOpen = false;

    window.EngCoachChatTimer = {
        isRunning() {
            return !!state.isRunning;
        },
        getSeconds() {
            return Math.max(0, Math.floor(state.accumulatedMs / 1000));
        },
        format() {
            const total = this.getSeconds();
            const m = String(Math.floor(total / 60)).padStart(2, '0');
            const s = String(total % 60).padStart(2, '0');
            return `${m}:${s}`;
        },
        start() {
            if (state.isRunning) return;
            const now = Date.now();
            state.isRunning = true;
            state.lastActiveAt = now;
            lastTick = now;
            saveState(state);
            renderTimerDOM();
        },
        end() {
            state = defaultState();
            lastTick = Date.now();
            saveState(state);
            renderTimerDOM();
        },
        reset() {
            this.end();
        }
    };

    window.resetChatSessionTimer = function () {
        window.EngCoachChatTimer.end();
    };

    function findTimerContainer() {
        const timerLabel = Array.from(document.querySelectorAll('div, span, p')).find(
            (el) => el.children.length === 0 && /^Session Timer$/i.test(el.textContent.trim())
        );
        return timerLabel ? { label: timerLabel, box: timerLabel.parentElement } : null;
    }

    function findSessionSummaryPanel() {
        const heading = Array.from(document.querySelectorAll('h1, h2, h3, div, span')).find(
            (el) => el.children.length === 0 && /^Session Summary$/i.test(el.textContent.trim())
        );
        if (!heading) return null;
        return heading.closest('aside') || heading.closest('div[class*="hidden"]') || heading.parentElement?.parentElement;
    }

    window.toggleMobileSessionSummary = function (forceState) {
        const panel = findSessionSummaryPanel();
        const backdrop = document.getElementById('mobile-session-backdrop');
        if (!panel) return;

        mobileDrawerOpen = typeof forceState === 'boolean' ? forceState : !mobileDrawerOpen;

        if (mobileDrawerOpen) {
            panel.classList.remove('hidden');
            panel.setAttribute('data-mobile-drawer-open', 'true');
            if (backdrop) backdrop.classList.remove('hidden');
        } else {
            panel.classList.add('hidden');
            panel.removeAttribute('data-mobile-drawer-open');
            if (backdrop) backdrop.classList.add('hidden');
        }
    };

    function setupMobileSessionUI() {
        if (!window.location.pathname.startsWith('/chat')) return;

        const panel = findSessionSummaryPanel();
        if (panel && !panel.id) {
            panel.id = 'session-summary-panel';
            panel.classList.add(
                'lg:block',
                'lg:static',
                'lg:inset-auto',
                'lg:z-auto',
                'lg:max-h-none',
                'lg:overflow-visible',
                'lg:rounded-3xl',
                'lg:shadow-sm'
            );

            // Tambahkan tombol tutup (✕) khusus mobile di header Session Summary
            const summaryTitle = Array.from(panel.querySelectorAll('h1, h2, h3, div, span')).find(
                (el) => el.children.length === 0 && /^Session Summary$/i.test(el.textContent.trim())
            );
            if (summaryTitle && summaryTitle.parentElement && !document.getElementById('close-mobile-summary-btn')) {
                const closeBtn = document.createElement('button');
                closeBtn.id = 'close-mobile-summary-btn';
                closeBtn.type = 'button';
                closeBtn.innerHTML = '✕';
                closeBtn.title = 'Close Session Summary';
                closeBtn.className = 'lg:hidden ml-2 w-7 h-7 rounded-full bg-slate-200/80 dark:bg-slate-800 text-slate-600 dark:text-slate-300 text-xs font-extrabold inline-flex items-center justify-center cursor-pointer';
                closeBtn.onclick = () => window.toggleMobileSessionSummary(false);
                summaryTitle.parentElement.appendChild(closeBtn);
            }
        }

        // Backdrop gelap saat drawer terbuka di HP
        if (!document.getElementById('mobile-session-backdrop')) {
            const backdrop = document.createElement('div');
            backdrop.id = 'mobile-session-backdrop';
            backdrop.className = 'hidden fixed inset-0 bg-slate-950/60 backdrop-blur-xs z-40 lg:hidden';
            backdrop.onclick = () => window.toggleMobileSessionSummary(false);
            document.body.appendChild(backdrop);
        }

        // Sisipkan Mobile Session Bar tepat di bawah header "EngCoach Conversation"
        if (!document.getElementById('mobile-session-summary-bar')) {
            const convTitle = Array.from(document.querySelectorAll('h1, h2, h3, div, span')).find(
                (el) => el.children.length === 0 && /EngCoach Conversation/i.test(el.textContent.trim())
            );
            const chatHeaderRow = convTitle ? (convTitle.closest('div[class*="border-b"]') || convTitle.parentElement?.parentElement) : null;

            if (chatHeaderRow && chatHeaderRow.parentElement) {
                const bar = document.createElement('div');
                bar.id = 'mobile-session-summary-bar';
                bar.className = 'lg:hidden px-3.5 py-2 border-b border-slate-200/70 dark:border-slate-800 bg-slate-50/90 dark:bg-[#131B2E] flex items-center justify-between gap-2';
                bar.innerHTML = `
                    <div class="flex items-center gap-2 min-w-0">
                        <span id="mobile-live-dot" class="w-2 h-2 rounded-full bg-slate-400 shrink-0"></span>
                        <span class="text-[11px] font-bold text-slate-500 dark:text-slate-400">Session</span>
                        <span id="mobile-timer-readout" class="text-xs font-extrabold text-slate-900 dark:text-white tabular-nums">00:00</span>
                    </div>
                    <div class="flex items-center gap-1.5 shrink-0">
                        <button type="button" id="mobile-quick-start-btn"
                                class="px-2.5 py-1 rounded-lg bg-[#4F46E5] text-white text-[11px] font-bold cursor-pointer">
                            Start
                        </button>
                        <button type="button" id="mobile-open-summary-btn"
                                class="px-2.5 py-1 rounded-lg bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 text-[11px] font-extrabold cursor-pointer">
                            Summary ▾
                        </button>
                    </div>
                `;
                chatHeaderRow.insertAdjacentElement('afterend', bar);

                document.getElementById('mobile-quick-start-btn').onclick = (e) => {
                    e.stopPropagation();
                    if (window.EngCoachChatTimer.isRunning()) {
                        window.EngCoachChatTimer.end();
                    } else {
                        window.EngCoachChatTimer.start();
                    }
                };
                document.getElementById('mobile-open-summary-btn').onclick = () => {
                    window.toggleMobileSessionSummary(true);
                };
            }
        }
    }

    function renderTimerDOM() {
        if (!window.location.pathname.startsWith('/chat')) return;
        const formatted = window.EngCoachChatTimer.format();
        const running = window.EngCoachChatTimer.isRunning();

        const directEl = document.querySelector('[data-chat-timer-value="true"]');
        if (directEl) {
            if (directEl.textContent.trim() !== formatted) {
                directEl.textContent = formatted;
            }
        } else {
            const found = findTimerContainer();
            if (found && found.box) {
                const valEl = Array.from(found.box.querySelectorAll('div, span, p')).find(
                    (el) => el !== found.label && /^\d{1,4}:\d{2}$/.test(el.textContent.trim())
                );
                if (valEl && valEl.textContent.trim() !== formatted) {
                    valEl.textContent = formatted;
                }
            }
        }

        // Update Mobile Bar readout
        const mobileReadout = document.getElementById('mobile-timer-readout');
        const mobileDot = document.getElementById('mobile-live-dot');
        const mobileQuickBtn = document.getElementById('mobile-quick-start-btn');
        if (mobileReadout && mobileReadout.textContent !== formatted) {
            mobileReadout.textContent = formatted;
        }
        if (mobileDot) {
            mobileDot.className = running
                ? 'w-2 h-2 rounded-full bg-emerald-400 animate-pulse shrink-0'
                : 'w-2 h-2 rounded-full bg-slate-400 shrink-0';
        }
        if (mobileQuickBtn) {
            mobileQuickBtn.textContent = running ? 'End' : 'Start';
            mobileQuickBtn.className = running
                ? 'px-2.5 py-1 rounded-lg bg-rose-500/20 text-rose-500 text-[11px] font-bold cursor-pointer'
                : 'px-2.5 py-1 rounded-lg bg-[#4F46E5] text-white text-[11px] font-bold cursor-pointer';
        }

        // Update Desktop / Drawer Start & End buttons
        const startBtn = document.getElementById('start-chat-session-btn');
        const endBtn = document.getElementById('end-chat-session-btn');
        if (startBtn && endBtn) {
            if (running) {
                startBtn.disabled = true;
                startBtn.textContent = 'Running';
                startBtn.className = 'inline-flex items-center px-2.5 py-1 rounded-lg bg-emerald-500/15 text-emerald-600 dark:text-emerald-400 text-[11px] font-bold cursor-default';

                endBtn.disabled = false;
                endBtn.className = 'inline-flex items-center px-2.5 py-1 rounded-lg bg-rose-500/15 hover:bg-rose-500/25 text-rose-500 text-[11px] font-bold transition cursor-pointer';
            } else {
                startBtn.disabled = false;
                startBtn.textContent = 'Start Session';
                startBtn.className = 'inline-flex items-center px-2.5 py-1 rounded-lg bg-[#4F46E5] hover:bg-[#4338CA] text-white text-[11px] font-bold transition cursor-pointer shadow-xs';

                endBtn.disabled = true;
                endBtn.className = 'inline-flex items-center px-2.5 py-1 rounded-lg bg-slate-200/70 dark:bg-slate-800 text-slate-400 text-[11px] font-bold opacity-50 cursor-not-allowed';
            }
        }
    }

    function ensureSessionButtons() {
        if (!window.location.pathname.startsWith('/chat')) return;
        setupMobileSessionUI();

        const found = findTimerContainer();
        if (!found || !found.box) return;

        const oldEnd = document.getElementById('end-chat-session-btn');
        if (oldEnd && !document.getElementById('chat-session-controls')) {
            oldEnd.remove();
        }

        if (!document.getElementById('chat-session-controls')) {
            const controls = document.createElement('div');
            controls.id = 'chat-session-controls';
            controls.className = 'mt-2.5 flex flex-wrap items-center gap-1.5';

            const startBtn = document.createElement('button');
            startBtn.id = 'start-chat-session-btn';
            startBtn.type = 'button';
            startBtn.textContent = 'Start Session';
            startBtn.onclick = () => window.EngCoachChatTimer.start();

            const endBtn = document.createElement('button');
            endBtn.id = 'end-chat-session-btn';
            endBtn.type = 'button';
            endBtn.textContent = 'End Session';
            endBtn.onclick = () => window.EngCoachChatTimer.end();

            controls.appendChild(startBtn);
            controls.appendChild(endBtn);
            found.box.appendChild(controls);
        }

        renderTimerDOM();
    }

    window.initPersistentChatTimer = function () {
        document.querySelectorAll('a[href*="logout"], button[data-logout]').forEach((btn) => {
            btn.addEventListener('click', () => {
                try { sessionStorage.removeItem(STORAGE_KEY); } catch (_) {}
            });
        });

        const greetingEl = document.querySelector('[data-user-greeting]') ||
            Array.from(document.querySelectorAll('h1, h2')).find((el) => /Good (morning|afternoon|evening|day)/i.test(el.textContent));
        if (greetingEl && window.getTimeBasedGreeting) {
            const currentTxt = greetingEl.textContent.trim();
            const commaIdx = currentTxt.indexOf(',');
            const namePart = commaIdx !== -1 ? currentTxt.slice(commaIdx) : '';
            greetingEl.textContent = `${window.getTimeBasedGreeting()}${namePart}`;
        }

        if (!window.location.pathname.startsWith('/chat')) return;

        state = loadState();
        lastTick = Date.now();
        saveState(state);

        ensureSessionButtons();
        setTimeout(ensureSessionButtons, 150);

        if (window.__engcoachChatTimerInterval) {
            clearInterval(window.__engcoachChatTimerInterval);
        }

        window.__engcoachChatTimerInterval = setInterval(() => {
            const now = Date.now();
            const delta = now - lastTick;
            lastTick = now;

            if (state.isRunning && !document.hidden && delta > 0) {
                state.accumulatedMs += Math.min(delta, 2000);
                state.lastActiveAt = now;
                saveState(state);
            }
            renderTimerDOM();
        }, 1000);
    };

    document.addEventListener('DOMContentLoaded', () => {
        window.initPersistentChatTimer();
    });
})();

// ============================================================================
// Avatar Profil Header -> Langsung ke /profile + Bersihkan Subheader Kosong
// ============================================================================
(function bindHeaderAvatarToProfile() {
    function wireAvatar() {
        // 1. Klik foto profil di header kanan atas langsung pindah ke /profile
        const explicitAvatar = document.querySelector('[data-user-avatar]');
        if (explicitAvatar) {
            if (explicitAvatar.tagName === 'A') {
                explicitAvatar.setAttribute('href', '/profile');
            }
            explicitAvatar.style.cursor = 'pointer';
            explicitAvatar.title = 'Open Profile';
            explicitAvatar.addEventListener('click', (e) => {
                e.preventDefault();
                window.location.href = '/profile';
            });
        } else {
            const headerScope = document.querySelector('header') || document.body;
            const avatarImgs = Array.from(headerScope.querySelectorAll('img')).filter((img) => {
                const rect = img.getBoundingClientRect();
                return rect.top >= 0 && rect.top < 120 && rect.width >= 28 && rect.width <= 64;
            });
            avatarImgs.forEach((img) => {
                const clickable = img.closest('a, button') || img.parentElement || img;
                if (clickable.tagName === 'A') {
                    clickable.setAttribute('href', '/profile');
                }
                clickable.style.cursor = 'pointer';
                clickable.title = 'Open Profile';
                clickable.addEventListener('click', (e) => {
                    e.preventDefault();
                    window.location.href = '/profile';
                });
            });
        }

        // 2. Pastikan subheader Profile & Settings / Smart Dictionary benar-benar hilang tanpa menyisakan ruang
        const path = window.location.pathname || '';
        if (path.startsWith('/profile') || path.startsWith('/dictionary')) {
            document.querySelectorAll('h1, h2').forEach((h) => {
                const t = (h.textContent || '').trim();
                if (/^Profile\s*&\s*Settings$/i.test(t) || /^Smart Dictionary\s*&\s*Vocab Bank$/i.test(t)) {
                    const row = h.parentElement?.parentElement || h.parentElement || h;
                    if (row && !row.querySelector('input, form')) {
                        row.remove();
                    }
                }
            });
        }
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', wireAvatar);
    } else {
        wireAvatar();
    }
    setTimeout(wireAvatar, 200);
})();

// ============================================================================
// Global Enter-to-Send & Enter-to-Save Shortcut (Chat, Profile, Vocab, Modals)
// ============================================================================
(function setupGlobalEnterSubmit() {
    let lastTriggerAt = 0;

    function isVisible(el) {
        if (!el || el.disabled) return false;
        const style = window.getComputedStyle(el);
        if (style.display === 'none' || style.visibility === 'hidden' || style.opacity === '0') return false;
        const rect = el.getBoundingClientRect();
        return rect.width > 0 && rect.height > 0;
    }

    function isExcludedButton(btn) {
        const label = ((btn.textContent || '') + ' ' + (btn.getAttribute('aria-label') || '') + ' ' + (btn.title || '')).trim();
        return /\b(cancel|batal|close|tutup|reset|delete|hapus|remove|mic|microphone|voice|record|avatar|photo|foto|logout|keluar|back|kembali|end session)\b/i.test(label) ||
               /^[✕✖×←]$/.test((btn.textContent || '').trim());
    }

    function isPrimaryActionButton(btn) {
        if (!isVisible(btn) || isExcludedButton(btn)) return false;
        const label = ((btn.textContent || '') + ' ' + (btn.getAttribute('aria-label') || '') + ' ' + (btn.title || '')).trim();
        if (btn.type === 'submit') return true;
        return /\b(save|simpan|update|perbarui|apply|terapkan|done|selesai|confirm|konfirmasi|submit|send|kirim|add|tambah|search|cari|check|periksa|evaluate)\b/i.test(label) ||
               /^[✓✔]$/.test((btn.textContent || '').trim());
    }

    function findBestActionButton(inputEl) {
        // 1. Jika berada di dalam <form> yang punya tombol submit eksplisit
        const form = inputEl.closest('form');
        if (form) {
            const submitBtn = Array.from(form.querySelectorAll('button[type="submit"], input[type="submit"]')).find(isVisible);
            if (submitBtn) return submitBtn;

            const formActionBtn = Array.from(form.querySelectorAll('button')).find(isPrimaryActionButton);
            if (formActionBtn) return formActionBtn;
        }

        // 2. Telusuri container terdekat ke atas (inline box -> modal/dialog -> card)
        let scope = inputEl.parentElement;
        for (let depth = 0; depth < 6 && scope && scope !== document.body; depth++) {
            const buttons = Array.from(scope.querySelectorAll('button')).filter(isPrimaryActionButton);
            if (buttons.length > 0) {
                // Prioritaskan tombol Save / Submit / Send / Check terakhir di dalam container aktif
                return buttons[buttons.length - 1];
            }
            if (scope.matches('[role="dialog"], [aria-modal="true"], .rounded-3xl')) {
                break;
            }
            scope = scope.parentElement;
        }
        return null;
    }

    function isMainChatComposerInput(el) {
        if (!window.location.pathname.startsWith('/chat')) return false;
        if (el.closest('[role="dialog"], [aria-modal="true"], #session-summary-panel')) return false;
        const ph = (el.getAttribute('placeholder') || '').toLowerCase();
        return /type|speak|message|chat|english|reply|kirim/.test(ph) || !!el.closest('footer, [class*="bottom"]');
    }

    function findChatSendButton(inputEl) {
        let scope = inputEl.parentElement;
        for (let depth = 0; depth < 4 && scope && scope !== document.body; depth++) {
            const btns = Array.from(scope.querySelectorAll('button')).filter((b) => {
                if (!isVisible(b) || isExcludedButton(b)) return false;
                const txt = (b.textContent || '').trim();
                const aria = ((b.getAttribute('aria-label') || '') + ' ' + (b.title || '')).toLowerCase();
                // Hindari tombol mikrofon di kiri input chat
                if (/mic|voice|record|speak/.test(aria)) return false;
                return b.type === 'submit' || /send|kirim/.test(aria) || /send|kirim/i.test(txt) || (b.querySelector('svg') && b.compareDocumentPosition(inputEl) & Node.DOCUMENT_POSITION_PRECEDING);
            });
            if (btns.length > 0) return btns[btns.length - 1];
            scope = scope.parentElement;
        }
        return null;
    }

    document.addEventListener('keydown', function (e) {
        if (e.key !== 'Enter' || e.isComposing || e.altKey) return;

        const target = e.target;
        if (!target || !(target instanceof HTMLElement)) return;

        const tag = target.tagName;
        if (tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT') return;

        if (tag === 'INPUT') {
            const ignoredTypes = ['checkbox', 'radio', 'file', 'button', 'submit', 'reset', 'range', 'color', 'hidden'];
            if (ignoredTypes.includes((target.type || 'text').toLowerCase())) return;
        }

        // A. Input Chat Utama: Enter = Kirim pesan, Shift+Enter = Baris baru
        if (isMainChatComposerInput(target)) {
            if (e.shiftKey) return;
            e.preventDefault();
            e.stopPropagation();

            const val = (target.value || '').trim();
            if (!val) return;

            const now = Date.now();
            if (now - lastTriggerAt < 250) return;
            lastTriggerAt = now;

            target.dispatchEvent(new Event('input', { bubbles: true }));
            const sendBtn = findChatSendButton(target);
            if (sendBtn) {
                sendBtn.click();
            } else if (target.form) {
                target.form.requestSubmit();
            }
            return;
        }

        // B. Textarea panjang (Writing / Speaking / Bio): Enter = Baris baru, Ctrl+Enter = Simpan/Submit
        if (tag === 'TEXTAREA') {
            if (!e.ctrlKey && !e.metaKey) return;
            const actionBtn = findBestActionButton(target);
            if (!actionBtn) return;

            e.preventDefault();
            const now = Date.now();
            if (now - lastTriggerAt < 250) return;
            lastTriggerAt = now;

            target.dispatchEvent(new Event('input', { bubbles: true }));
            actionBtn.click();
            return;
        }

        // C. Semua <input> & <select> 1-baris (Edit Profile, + Add Vocab, Dictionary, Modal)
        if (e.shiftKey) return;

        // Jika input sudah punya handler @keydown.enter bawaan Alpine, biarkan jalan normal
        if (target.hasAttribute('@keydown.enter') || target.hasAttribute('x-on:keydown.enter') || typeof target.onkeydown === 'function') {
            return;
        }

        const actionBtn = findBestActionButton(target);
        if (!actionBtn) return;

        e.preventDefault();
        const now = Date.now();
        if (now - lastTriggerAt < 250) return;
        lastTriggerAt = now;

        target.dispatchEvent(new Event('input', { bubbles: true }));
        target.dispatchEvent(new Event('change', { bubbles: true }));
        actionBtn.click();
    }, true);
})();