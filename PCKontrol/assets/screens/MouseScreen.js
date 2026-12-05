import React, { useState, useEffect, useRef, useMemo, useCallback } from 'react';
import {
    View,
    Text,
    StyleSheet,
    TouchableOpacity,
    PanResponder,
    Platform,
    Vibration,
    Animated,
} from 'react-native';
import Svg, { Defs, Pattern, Circle, Rect } from 'react-native-svg';
import { FontAwesome5 } from '@expo/vector-icons';
import * as ScreenOrientation from 'expo-screen-orientation';
import AsyncStorage from '@react-native-async-storage/async-storage';
import { StatusBar } from 'expo-status-bar';
import * as NavigationBar from 'expo-navigation-bar';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useTranslation } from 'react-i18next';
import { getAuthHeaders, getWsAuthQuery } from '../../utils/api';

const SPEED_PRESETS = [
    { label: '1x', factor: 1.5 },
    { label: '2x', factor: 2.2 },
    { label: '3x', factor: 3.2 },
];

const GRID_STEP = 24; // 24px aralıklı estetik ızgara
const DOT_COUNT = 18;  // Havuzdaki grimsi ızgara noktacıkları

const MouseScreen = ({ navigation }) => {
    const insets = useSafeAreaInsets();
    const { t } = useTranslation();
    const [baseUrl, setBaseUrl] = useState('');
    const [wsConnected, setWsConnected] = useState(false);
    const [speedIndex, setSpeedIndex] = useState(1); // Varsayılan 2x

    const wsRef = useRef(null);
    const tokenRef = useRef('');
    const reconnectTimerRef = useRef(null);
    const isComponentMounted = useRef(true);
    const isFocusedRef = useRef(false);

    // Hareket & Fizik Motoru Ref'leri
    const lastTouch = useRef({ x: 0, y: 0, id: null, count: 0, time: 0 });
    const touchStart = useRef({ x: 0, y: 0, maxTouches: 0 });
    const emaDelta = useRef({ x: 0, y: 0 });
    const scrollAccum = useRef(0);
    const pendingMove = useRef({ dx: 0, dy: 0 });
    const rafId = useRef(null); // trailing flush timer
    const lastSendTime = useRef(0);
    const lastHttpSendTime = useRef(0);
    const speedFactorRef = useRef(SPEED_PRESETS[1].factor);
    const baseUrlRef = useRef('');

    // Trackpad Konumu
    const trackpadRef = useRef(null);
    const trackpadOffset = useRef({ x: 0, y: 0 });

    // Parmağın Çevresindeki Grimsi Izgara Noktaları Havuzu (Sıfır Yük - useNativeDriver)
    const gridDots = useRef(
        Array.from({ length: DOT_COUNT }, () => ({
            x: new Animated.Value(-100),
            y: new Animated.Value(-100),
            opacity: new Animated.Value(0),
            scale: new Animated.Value(0),
        }))
    ).current;

    const dotIndex = useRef(0);
    const lastDotTime = useRef(0);

    // Parmağın çevresinde ızgara üstünde parıldayıp sönen minik grimsi noktacıklar
    const triggerGridDots = (px, py) => {
        const now = Date.now();
        if (now - lastDotTime.current < 65) return; // JS thread yükünü düşük tut
        lastDotTime.current = now;

        // En yakın ızgara kesişim noktaları
        const snapX = Math.round(px / GRID_STEP) * GRID_STEP;
        const snapY = Math.round(py / GRID_STEP) * GRID_STEP;

        // Parmağın etrafındaki komşu ızgara koordinatları
        const offsets = [
            [0, 0],
            [-GRID_STEP, 0],
            [GRID_STEP, 0],
            [0, -GRID_STEP],
            [0, GRID_STEP],
            [-GRID_STEP, -GRID_STEP],
            [GRID_STEP, -GRID_STEP],
            [-GRID_STEP, GRID_STEP],
            [GRID_STEP, GRID_STEP],
        ];

        const randOffset = offsets[Math.floor(Math.random() * offsets.length)];
        const targetX = snapX + randOffset[0];
        const targetY = snapY + randOffset[1];

        const dot = gridDots[dotIndex.current];
        dotIndex.current = (dotIndex.current + 1) % DOT_COUNT;

        dot.x.setValue(targetX);
        dot.y.setValue(targetY);
        dot.scale.setValue(1);
        dot.opacity.setValue(0.7);

        Animated.parallel([
            Animated.timing(dot.opacity, {
                toValue: 0,
                duration: 340,
                useNativeDriver: true,
            }),
            Animated.timing(dot.scale, {
                toValue: 0.35,
                duration: 340,
                useNativeDriver: true,
            }),
        ]).start();
    };

    // Hız değiştirme
    const cycleSpeed = () => {
        const nextIndex = (speedIndex + 1) % SPEED_PRESETS.length;
        setSpeedIndex(nextIndex);
        speedFactorRef.current = SPEED_PRESETS[nextIndex].factor;
        try {
            Vibration.vibrate(15);
        } catch {}
    };

    // WebSocket Bağlantısı
    const connectWebSocket = useCallback((ip, port, token = '') => {
        if (!ip || !port) return;

        try {
            if (wsRef.current) {
                wsRef.current.onclose = null;
                wsRef.current.close();
            }

            const tokenQuery = getWsAuthQuery(token);
            const wsUrl = `ws://${ip.trim()}:${port.trim()}/ws/mouse${tokenQuery}`;
            const ws = new WebSocket(wsUrl);

            ws.onopen = () => {
                if (!isComponentMounted.current) return;
                setWsConnected(true);
            };

            ws.onclose = () => {
                if (!isComponentMounted.current) return;
                setWsConnected(false);
                clearTimeout(reconnectTimerRef.current);
                if (isFocusedRef.current) {
                    reconnectTimerRef.current = setTimeout(() => {
                        if (isComponentMounted.current && isFocusedRef.current) {
                            connectWebSocket(ip, port, token);
                        }
                    }, 2500);
                }
            };

            ws.onerror = () => {
                if (!isComponentMounted.current) return;
                setWsConnected(false);
            };

            wsRef.current = ws;
        } catch {
            setWsConnected(false);
        }
    }, []);

    const loadSettings = useCallback(async () => {
        try {
            const savedIP = await AsyncStorage.getItem('@pc_ip_address');
            const savedPort = await AsyncStorage.getItem('@pc_port') || '9090';
            const savedToken = (await AsyncStorage.getItem('@pc_token'))?.trim() || '';
            tokenRef.current = savedToken;
            if (savedIP && savedPort) {
                const url = `http://${savedIP.trim()}:${savedPort.trim()}`;
                baseUrlRef.current = url;
                setBaseUrl(url);
                connectWebSocket(savedIP, savedPort, savedToken);
            }
        } catch {}
    }, [connectWebSocket]);

    useEffect(() => {
        isComponentMounted.current = true;

        const unsubscribeFocus = navigation.addListener('focus', () => {
            isFocusedRef.current = true;
            try {
                ScreenOrientation.lockAsync(ScreenOrientation.OrientationLock.LANDSCAPE_RIGHT);
            } catch {}
            if (Platform.OS === 'android' && NavigationBar?.setVisibilityAsync) {
                try {
                    NavigationBar.setVisibilityAsync('hidden');
                } catch {}
            }
            loadSettings();
        });

        const unsubscribeBlur = navigation.addListener('blur', () => {
            isFocusedRef.current = false;
            if (Platform.OS === 'android' && NavigationBar?.setVisibilityAsync) {
                try {
                    NavigationBar.setVisibilityAsync('visible');
                } catch {}
            }
            try {
                ScreenOrientation.lockAsync(ScreenOrientation.OrientationLock.PORTRAIT_UP);
            } catch {}

            clearTimeout(reconnectTimerRef.current);
            if (wsRef.current) {
                wsRef.current.onclose = null;
                wsRef.current.close();
                wsRef.current = null;
            }
            setWsConnected(false);
            if (rafId.current) {
                clearTimeout(rafId.current);
                rafId.current = null;
            }
        });

        return () => {
            isComponentMounted.current = false;
            isFocusedRef.current = false;
            unsubscribeFocus();
            unsubscribeBlur();
            clearTimeout(reconnectTimerRef.current);
            if (wsRef.current) {
                wsRef.current.onclose = null;
                wsRef.current.close();
                wsRef.current = null;
            }
            clearTimeout(reconnectTimerRef.current);
            if (rafId.current) {
                clearTimeout(rafId.current);
                rafId.current = null;
            }
        };
    }, [navigation, loadSettings]);

    // Anlık Paket İletimi (WebSocket float alt-piksel gönderimi)
    const dispatchMouseMove = (dx, dy) => {
        if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
            wsRef.current.send(`m ${dx.toFixed(2)} ${dy.toFixed(2)}`);
        } else if (baseUrlRef.current) {
            const now = Date.now();
            if (now - lastHttpSendTime.current < 25) return;
            lastHttpSendTime.current = now;
            const ix = Math.round(dx);
            const iy = Math.round(dy);
            if (ix === 0 && iy === 0) return;
            try {
                fetch(`${baseUrlRef.current}/mouse-move?dx=${ix}&dy=${iy}`, { headers: getAuthHeaders(tokenRef.current) });
            } catch {}
        }
    };

    // Hız (vx, vy = px/ms) bazlı ivmelenme ve zaman aralığından bağımsız EMA
    const queueMouseMove = (rawDx, rawDy, dtMs) => {
        const safeDt = Math.max(4, dtMs);
        const vx = rawDx / safeDt;
        const vy = rawDy / safeDt;
        const speed = Math.hypot(vx, vy); // px/ms

        // Hız vektörünü yumuşat (dt değişimlerinden etkilenmez)
        const emaAlpha = Math.min(0.94, 0.58 + speed * 0.35);
        emaDelta.current.x = emaAlpha * vx + (1 - emaAlpha) * emaDelta.current.x;
        emaDelta.current.y = emaAlpha * vy + (1 - emaAlpha) * emaDelta.current.y;

        const smoothDx = emaDelta.current.x * safeDt;
        const smoothDy = emaDelta.current.y * safeDt;

        // Zamandan bağımsız hassas ivme eğrisi
        const accel = 1 + Math.min(Math.pow(speed * 0.9, 1.15), 1.6);
        const factor = speedFactorRef.current * accel;

        pendingMove.current.dx += smoothDx * factor;
        pendingMove.current.dy += smoothDy * factor;

        // Render karesine (requestAnimationFrame) bağlı kalmadan hemen gönder;
        // 6ms'den sık gelen mikro olayları birleştir.
        const since = Date.now() - lastSendTime.current;
        if (since >= 6) {
            if (rafId.current) {
                clearTimeout(rafId.current);
                rafId.current = null;
            }
            flushPendingMove();
        } else if (!rafId.current) {
            rafId.current = setTimeout(flushPendingMove, 6 - since);
        }
    };

    const flushPendingMove = () => {
        rafId.current = null;
        const sendX = pendingMove.current.dx;
        const sendY = pendingMove.current.dy;
        pendingMove.current.dx = 0;
        pendingMove.current.dy = 0;

        if (Math.abs(sendX) > 0.02 || Math.abs(sendY) > 0.02) {
            lastSendTime.current = Date.now();
            dispatchMouseMove(sendX, sendY);
        }
    };

    const sendMouseScroll = (deltaY) => {
        scrollAccum.current += deltaY;
        const threshold = 14;
        while (Math.abs(scrollAccum.current) >= threshold) {
            const step = scrollAccum.current > 0 ? 1 : -1;
            scrollAccum.current -= step * threshold;
            if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
                wsRef.current.send(`s ${step}`);
            } else if (baseUrlRef.current) {
                try {
                    fetch(`${baseUrlRef.current}/mouse-scroll?delta=${step}`, { headers: getAuthHeaders(tokenRef.current) });
                } catch {}
            }
        }
    };

    const sendMouseClick = (button) => {
        try {
            Vibration.vibrate(12);
        } catch {}

        if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
            wsRef.current.send(`c ${button}`);
        } else if (baseUrlRef.current) {
            try {
                fetch(`${baseUrlRef.current}/mouse-click?button=${button}`, { headers: getAuthHeaders(tokenRef.current) });
            } catch {}
        }
    };

    const getTouchCoords = (evt) => {
        const native = evt.nativeEvent;
        if (typeof native.locationX === 'number') {
            return { x: native.locationX, y: native.locationY };
        }
        if (native.touches && native.touches[0] && typeof native.touches[0].locationX === 'number') {
            return { x: native.touches[0].locationX, y: native.touches[0].locationY };
        }
        if (native.pageX != null) {
            return {
                x: native.pageX - trackpadOffset.current.x,
                y: native.pageY - trackpadOffset.current.y,
            };
        }
        return null;
    };

    const panResponder = useMemo(() =>
        PanResponder.create({
            onStartShouldSetPanResponder: () => true,
            onStartShouldSetPanResponderCapture: () => false,
            onMoveShouldSetPanResponder: () => true,
            onMoveShouldSetPanResponderCapture: () => true,
            onPanResponderTerminationRequest: () => false,
            onShouldBlockNativeResponder: () => true,

            onPanResponderGrant: (evt) => {
                const touches = evt.nativeEvent.touches || [];
                const t0 = touches[0];
                const now = Date.now();
                lastTouch.current = {
                    x: t0 ? t0.pageX : 0,
                    y: t0 ? t0.pageY : 0,
                    id: t0 ? t0.identifier : null,
                    count: touches.length,
                    time: now,
                };
                touchStart.current = {
                    x: t0 ? t0.pageX : 0,
                    y: t0 ? t0.pageY : 0,
                    maxTouches: touches.length,
                };
                emaDelta.current = { x: 0, y: 0 };
                scrollAccum.current = 0;
                pendingMove.current = { dx: 0, dy: 0 };

                const coords = getTouchCoords(evt);
                if (coords) {
                    triggerGridDots(coords.x, coords.y);
                }
            },
            onPanResponderMove: (evt) => {
                const touches = evt.nativeEvent.touches || [];
                if (touches.length === 0) return;

                const t0 = touches[0];
                const now = Date.now();
                touchStart.current.maxTouches = Math.max(touchStart.current.maxTouches, touches.length);

                const coords = getTouchCoords(evt);
                if (coords) {
                    triggerGridDots(coords.x, coords.y);
                }

                // Parmak sayısı veya aktif parmak kimliği değiştiyse sıçramayı önlemek için yeniden referans al
                if (lastTouch.current.count !== touches.length || lastTouch.current.id !== t0.identifier) {
                    lastTouch.current = {
                        x: t0.pageX,
                        y: t0.pageY,
                        id: t0.identifier,
                        count: touches.length,
                        time: now,
                    };
                    emaDelta.current = { x: 0, y: 0 };
                    return;
                }

                const dx = t0.pageX - lastTouch.current.x;
                const dy = t0.pageY - lastTouch.current.y;
                const dtMs = Math.max(4, Math.min(50, now - lastTouch.current.time));

                lastTouch.current = {
                    x: t0.pageX,
                    y: t0.pageY,
                    id: t0.identifier,
                    count: touches.length,
                    time: now,
                };

                if (touches.length === 2) {
                    if (Math.abs(dy) > 0.2) {
                        sendMouseScroll(dy);
                    }
                } else if (touches.length === 1) {
                    if (Math.abs(dx) > 0.05 || Math.abs(dy) > 0.05) {
                        queueMouseMove(dx, dy, dtMs);
                    }
                }
            },
            onPanResponderRelease: (evt, gestureState) => {
                if (rafId.current) {
                    clearTimeout(rafId.current);
                    rafId.current = null;
                }
                flushPendingMove();

                const movedDist = Math.hypot(gestureState.dx, gestureState.dy);
                if (movedDist < 7) {
                    if (touchStart.current.maxTouches >= 2 || (evt.nativeEvent.changedTouches && evt.nativeEvent.changedTouches.length >= 2)) {
                        sendMouseClick('right');
                    } else {
                        sendMouseClick('left');
                    }
                }
                emaDelta.current = { x: 0, y: 0 };
                scrollAccum.current = 0;
                pendingMove.current = { dx: 0, dy: 0 };
                lastTouch.current.count = 0;
            },
            onPanResponderTerminate: () => {
                emaDelta.current = { x: 0, y: 0 };
                scrollAccum.current = 0;
                pendingMove.current = { dx: 0, dy: 0 };
                lastTouch.current.count = 0;
            },
        })
    , []);

    const isConnected = wsConnected;
    const statusLabel = isConnected ? (t('home.status_connected') || 'Bağlı') : (t('home.status_disconnected') || 'Bağlantı Yok');

    return (
        <View style={styles.container}>
            <StatusBar hidden />

            {/* Üst Bar (Landscape) */}
            <View style={[
                styles.header, 
                { 
                    paddingLeft: Math.max(insets.left, 20), 
                    paddingRight: Math.max(insets.right, 20),
                    paddingTop: Math.max(insets.top, 8),
                }
            ]}>
                <View style={styles.headerLeft}>
                    <TouchableOpacity
                        onPress={() => navigation.goBack()}
                        style={styles.backButton}
                        activeOpacity={0.7}
                    >
                        <FontAwesome5 name="chevron-left" size={15} color="#E2E8F0" />
                    </TouchableOpacity>
                    <Text style={styles.headerTitle}>{t('mouse.title')}</Text>
                </View>

                <View style={styles.headerRight}>
                    {/* Hız / Hassasiyet Değiştirici Buton (Bordersız) */}
                    <TouchableOpacity
                        onPress={cycleSpeed}
                        style={styles.speedBtn}
                        activeOpacity={0.7}
                    >
                        <FontAwesome5 name="tachometer-alt" size={13} color="#9CA0AC" style={{ marginRight: 6 }} />
                        <Text style={styles.speedBtnText}>{SPEED_PRESETS[speedIndex].label}</Text>
                    </TouchableOpacity>

                    <TouchableOpacity
                        onPress={() => navigation.navigate('Keyboard')}
                        style={styles.actionBtn}
                        activeOpacity={0.7}
                    >
                        <FontAwesome5 name="keyboard" size={14} color="#E2E8F0" />
                    </TouchableOpacity>

                    {/* Sade Durum Rozeti (Sadece Bağlı / Bağlantı Yok) */}
                    <View style={styles.statusPill}>
                        <View style={[styles.statusDot, { backgroundColor: isConnected ? '#22C55E' : '#EF4444' }]} />
                        <Text style={styles.statusText}>{statusLabel}</Text>
                    </View>
                </View>
            </View>

            {/* Touchpad Alanı (Bordersız & Dot-Grid Tabanlı) */}
            <View
                style={[
                    styles.mainArea,
                    {
                        paddingLeft: Math.max(insets.left, 16),
                        paddingRight: Math.max(insets.right, 16),
                        paddingBottom: Math.max(insets.bottom, 12),
                    }
                ]}
            >
                <View
                    ref={trackpadRef}
                    style={styles.trackpad}
                    onLayout={() => {
                        trackpadRef.current?.measure((x, y, width, height, pageX, pageY) => {
                            trackpadOffset.current = { x: pageX, y: pageY };
                        });
                    }}
                    {...panResponder.panHandlers}
                >
                    {/* 1. Izgara Arkasındaki Soluk Kutusuz Mouse İkonu ve Bilgilendirici Yazı */}
                    <View style={styles.watermarkContainer} pointerEvents="none">
                        <FontAwesome5 name="mouse" size={38} color="#9CA0AC" style={styles.watermarkIcon} />
                        <Text style={styles.watermarkTitle}>{t('mouse.touchpad_active') || 'Dokunmatik Yüzey'}</Text>
                        <Text style={styles.watermarkSub}>{t('mouse.gesture_hint')}</Text>
                    </View>

                    {/* 2. Statik Arka Plan Nokta Izgarası (Silüetin Üzerinden Geçen Hafif Izgara) */}
                    <Svg width="100%" height="100%" style={StyleSheet.absoluteFillObject} pointerEvents="none">
                        <Defs>
                            <Pattern id="dotMatrix" width={GRID_STEP} height={GRID_STEP} patternUnits="userSpaceOnUse">
                                <Circle cx={GRID_STEP / 2} cy={GRID_STEP / 2} r="1.1" fill="#FFFFFF" fillOpacity="0.08" />
                            </Pattern>
                        </Defs>
                        <Rect width="100%" height="100%" fill="url(#dotMatrix)" />
                    </Svg>

                    {/* Parmağın Çevresinde Izgara Üzerinde Parlayıp Sönen Grimsi Noktalar */}
                    {gridDots.map((dot, idx) => (
                        <Animated.View
                            key={idx}
                            pointerEvents="none"
                            style={[
                                styles.gridDot,
                                {
                                    transform: [
                                        { translateX: dot.x },
                                        { translateY: dot.y },
                                        { scale: dot.scale },
                                    ],
                                    opacity: dot.opacity,
                                },
                            ]}
                        />
                    ))}
                </View>

                {/* Alt Fiziksel Tıklama Tuşları (Bordersız) */}
                <View style={styles.buttonsBar}>
                    <TouchableOpacity
                        style={[styles.clickButton, styles.leftButton]}
                        onPress={() => sendMouseClick('left')}
                        activeOpacity={0.65}
                    >
                        <FontAwesome5 name="mouse" size={14} color="#9CA0AC" style={{ marginRight: 8 }} />
                        <Text style={styles.clickButtonText}>{t('mouse.left_click')}</Text>
                    </TouchableOpacity>

                    <TouchableOpacity
                        style={[styles.clickButton, styles.rightButton]}
                        onPress={() => sendMouseClick('right')}
                        activeOpacity={0.65}
                    >
                        <Text style={styles.clickButtonText}>{t('mouse.right_click')}</Text>
                        <FontAwesome5 name="mouse" size={14} color="#9CA0AC" style={{ marginLeft: 8 }} />
                    </TouchableOpacity>
                </View>
            </View>
        </View>
    );
};

const styles = StyleSheet.create({
    container: {
        flex: 1,
        backgroundColor: '#080808',
    },
    header: {
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'space-between',
        paddingBottom: 8,
        backgroundColor: '#080808',
        zIndex: 10,
    },
    headerLeft: {
        flexDirection: 'row',
        alignItems: 'center',
    },
    backButton: {
        width: 36,
        height: 36,
        borderRadius: 10,
        backgroundColor: '#1E1F24',
        justifyContent: 'center',
        alignItems: 'center',
        marginRight: 12,
    },
    headerTitle: {
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 17,
        letterSpacing: -0.3,
    },
    headerRight: {
        flexDirection: 'row',
        alignItems: 'center',
        gap: 8,
    },
    speedBtn: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        paddingHorizontal: 12,
        height: 36,
        borderRadius: 10,
    },
    speedBtnText: {
        color: '#E2E8F0',
        fontSize: 12,
        fontFamily: 'PlusJakartaSans_700Bold',
    },
    actionBtn: {
        width: 36,
        height: 36,
        borderRadius: 10,
        backgroundColor: '#1E1F24',
        alignItems: 'center',
        justifyContent: 'center',
    },
    statusPill: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        paddingHorizontal: 12,
        height: 36,
        borderRadius: 10,
        gap: 8,
    },
    statusDot: {
        width: 7,
        height: 7,
        borderRadius: 3.5,
    },
    statusText: {
        fontSize: 12,
        fontFamily: 'PlusJakartaSans_500Medium',
        color: '#9CA0AC',
    },
    mainArea: {
        flex: 1,
        backgroundColor: '#080808',
        gap: 8,
    },
    trackpad: {
        flex: 1,
        backgroundColor: '#111215',
        borderRadius: 18,
        justifyContent: 'center',
        alignItems: 'center',
        overflow: 'hidden',
    },
    watermarkContainer: {
        position: 'absolute',
        alignItems: 'center',
        justifyContent: 'center',
        opacity: 0.22,
        zIndex: 0,
    },
    watermarkIcon: {
        marginBottom: 8,
    },
    watermarkTitle: {
        color: '#FFFFFF',
        fontSize: 13,
        fontFamily: 'PlusJakartaSans_600SemiBold',
        letterSpacing: 0.3,
        marginBottom: 3,
    },
    watermarkSub: {
        color: '#9CA0AC',
        fontSize: 11,
        fontFamily: 'PlusJakartaSans_400Regular',
        letterSpacing: 0.2,
    },
    buttonsBar: {
        flexDirection: 'row',
        height: 48,
        gap: 8,
    },
    clickButton: {
        flex: 1,
        backgroundColor: '#1E1F24',
        borderRadius: 12,
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'center',
    },
    leftButton: {
        borderTopRightRadius: 6,
        borderBottomRightRadius: 6,
    },
    rightButton: {
        borderTopLeftRadius: 6,
        borderBottomLeftRadius: 6,
    },
    clickButtonText: {
        color: '#E2E8F0',
        fontSize: 12,
        fontFamily: 'PlusJakartaSans_700Bold',
        letterSpacing: 0.5,
    },
    // Arka plandaki ızgaraya tam oturan minik grimsi noktacık
    gridDot: {
        position: 'absolute',
        left: 0,
        top: 0,
        width: 4,
        height: 4,
        marginLeft: -2,
        marginTop: -2,
        borderRadius: 2,
        backgroundColor: '#A0A4B0',
    },
});

export default MouseScreen;
