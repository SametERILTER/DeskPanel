import React, { useState, useEffect, useRef, useMemo, useCallback } from 'react';
import {
    View,
    Text,
    StyleSheet,
    TouchableOpacity,
    Image,
    ActivityIndicator,
    Platform,
    Animated,
    PanResponder,
    Vibration,
    Alert,
    Share,
} from 'react-native';
import { FontAwesome5 } from '@expo/vector-icons';
import AsyncStorage from '@react-native-async-storage/async-storage';
import * as FileSystem from 'expo-file-system/legacy';
import * as ScreenOrientation from 'expo-screen-orientation';
import * as NavigationBar from 'expo-navigation-bar';
import { StatusBar } from 'expo-status-bar';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useTranslation } from 'react-i18next';
import { authFetch } from '../../utils/api';

const DOWNLOAD_DIR_KEY = '@download_dir_uri';

const ScreenShotScreen = ({ navigation }) => {
    const insets = useSafeAreaInsets();
    const { t } = useTranslation();
    const [image, setImage] = useState(null);
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [baseUrl, setBaseUrl] = useState('');
    const [isConnected, setIsConnected] = useState(false);
    const [autoRefresh, setAutoRefresh] = useState(false);
    const [currentZoomLevel, setCurrentZoomLevel] = useState(1);

    const tokenRef = useRef('');
    const rawBase64Ref = useRef('');
    const autoRefreshRef = useRef(false);
    const liveTimerRef = useRef(null);
    const isFetchingRef = useRef(false);
    const isMountedRef = useRef(true);

    // Animasyon ve Zoom Değerleri
    const scale = useRef(new Animated.Value(1)).current;
    const translateX = useRef(new Animated.Value(0)).current;
    const translateY = useRef(new Animated.Value(0)).current;

    // Güncel değerleri JS tarafında takip etme
    const scaleVal = useRef(1);
    const panVal = useRef({ x: 0, y: 0 });
    const lastDistance = useRef(0);
    const lastPan = useRef({ x: 0, y: 0 });
    const lastTapTime = useRef(0);

    useEffect(() => {
        isMountedRef.current = true;

        const unsubscribeFocus = navigation.addListener('focus', () => {
            if (Platform.OS === 'android' && NavigationBar?.setVisibilityAsync) {
                try {
                    NavigationBar.setVisibilityAsync('hidden');
                } catch {}
            }
            try {
                ScreenOrientation.lockAsync(ScreenOrientation.OrientationLock.LANDSCAPE_RIGHT);
            } catch {}
            loadSettings();
        });

        const unsubscribeBlur = navigation.addListener('blur', () => {
            setAutoRefresh(false);
            autoRefreshRef.current = false;
            if (liveTimerRef.current) clearTimeout(liveTimerRef.current);

            if (Platform.OS === 'android' && NavigationBar?.setVisibilityAsync) {
                try {
                    NavigationBar.setVisibilityAsync('visible');
                } catch {}
            }
            try {
                ScreenOrientation.lockAsync(ScreenOrientation.OrientationLock.PORTRAIT_UP);
            } catch {}
        });

        loadSettings();

        return () => {
            isMountedRef.current = false;
            autoRefreshRef.current = false;
            if (liveTimerRef.current) clearTimeout(liveTimerRef.current);
            unsubscribeFocus();
            unsubscribeBlur();
        };
    }, [navigation]);

    const loadSettings = async () => {
        try {
            const savedIP = await AsyncStorage.getItem('@pc_ip_address');
            const savedPort = await AsyncStorage.getItem('@pc_port') || '9090';
            const savedToken = (await AsyncStorage.getItem('@pc_token'))?.trim() || '';
            tokenRef.current = savedToken;
            if (savedIP && savedPort) {
                const url = `http://${savedIP.trim()}:${savedPort.trim()}`;
                setBaseUrl(url);
                fetchScreenshot(url, false);
            }
        } catch {}
    };

    // Zoom Sıfırlama
    const resetZoom = useCallback(() => {
        scaleVal.current = 1;
        panVal.current = { x: 0, y: 0 };
        setCurrentZoomLevel(1);

        Animated.parallel([
            Animated.spring(scale, { toValue: 1, useNativeDriver: true, friction: 7 }),
            Animated.spring(translateX, { toValue: 0, useNativeDriver: true, friction: 7 }),
            Animated.spring(translateY, { toValue: 0, useNativeDriver: true, friction: 7 }),
        ]).start();
    }, [scale, translateX, translateY]);

    const fetchScreenshot = useCallback(async (url = baseUrl, silent = false) => {
        if (!url || isFetchingRef.current) return;
        isFetchingRef.current = true;
        if (!silent) setLoading(true);

        try {
            const quality = silent ? 60 : 80;
            const response = await authFetch(`${url}/screenshot?quality=${quality}`, {}, tokenRef.current);
            if (!response.ok) {
                if (isMountedRef.current) setIsConnected(false);
                return;
            }
            const rawText = await response.text();
            const data = JSON.parse(rawText.replace(/[\u0000-\u001F]+/g, ''));
            if (data && data.image && isMountedRef.current) {
                const mime = data.mime || 'image/jpeg';
                rawBase64Ref.current = data.image;
                setImage(`data:${mime};base64,${data.image}`);
                setIsConnected(true);
                if (!silent) {
                    resetZoom();
                }
            }
        } catch (error) {
            if (isMountedRef.current) setIsConnected(false);
            if (!silent) console.error('Screenshot error:', error);
        } finally {
            isFetchingRef.current = false;
            if (!silent && isMountedRef.current) {
                setLoading(false);
            }
            if (autoRefreshRef.current && isMountedRef.current) {
                liveTimerRef.current = setTimeout(() => {
                    fetchScreenshot(url, true);
                }, 700);
            }
        }
    }, [baseUrl, resetZoom]);

    const toggleAutoRefresh = () => {
        try { Vibration.vibrate(10); } catch {}
        const next = !autoRefresh;
        setAutoRefresh(next);
        autoRefreshRef.current = next;

        if (liveTimerRef.current) clearTimeout(liveTimerRef.current);
        if (next && baseUrl) {
            fetchScreenshot(baseUrl, true);
        }
    };

    const handleSaveScreenshot = async () => {
        if (!rawBase64Ref.current || saving) return;
        try { Vibration.vibrate(12); } catch {}
        setSaving(true);

        const now = new Date();
        const stamp = now.toISOString().replace(/[:.]/g, '-').slice(0, 19);
        const fileName = `screenshot_${stamp}.jpg`;

        try {
            if (Platform.OS === 'android' && FileSystem.StorageAccessFramework) {
                let dirUri = await AsyncStorage.getItem(DOWNLOAD_DIR_KEY);
                if (!dirUri) {
                    const perm = await FileSystem.StorageAccessFramework.requestDirectoryPermissionsAsync();
                    if (!perm.granted) {
                        setSaving(false);
                        return;
                    }
                    dirUri = perm.directoryUri;
                    await AsyncStorage.setItem(DOWNLOAD_DIR_KEY, dirUri);
                }

                try {
                    const destUri = await FileSystem.StorageAccessFramework.createFileAsync(
                        dirUri,
                        fileName,
                        'image/jpeg'
                    );
                    await FileSystem.writeAsStringAsync(destUri, rawBase64Ref.current, {
                        encoding: FileSystem.EncodingType.Base64,
                    });
                    Alert.alert(t('power.success'), t('screenshot.saved'));
                    return;
                } catch {
                    await AsyncStorage.removeItem(DOWNLOAD_DIR_KEY);
                }
            }

            const docUri = `${FileSystem.documentDirectory}${fileName}`;
            await FileSystem.writeAsStringAsync(docUri, rawBase64Ref.current, {
                encoding: FileSystem.EncodingType.Base64,
            });
            if (Platform.OS === 'ios') {
                await Share.share({ url: docUri });
            } else {
                Alert.alert(t('power.success'), t('screenshot.saved'));
            }
        } catch (err) {
            console.error('Save screenshot error:', err);
            Alert.alert(t('deck.error'), t('screenshot.save_err'));
        } finally {
            setSaving(false);
        }
    };

    // Belirli bir Zoom seviyesine animasyonlu gitme
    const setZoom = useCallback((targetScale) => {
        const clampedScale = Math.min(Math.max(targetScale, 1), 4.5);
        scaleVal.current = clampedScale;
        setCurrentZoomLevel(Math.round(clampedScale * 10) / 10);

        if (clampedScale === 1) {
            panVal.current = { x: 0, y: 0 };
            Animated.parallel([
                Animated.spring(scale, { toValue: 1, useNativeDriver: true, friction: 7 }),
                Animated.spring(translateX, { toValue: 0, useNativeDriver: true, friction: 7 }),
                Animated.spring(translateY, { toValue: 0, useNativeDriver: true, friction: 7 }),
            ]).start();
        } else {
            Animated.spring(scale, {
                toValue: clampedScale,
                useNativeDriver: true,
                friction: 7,
            }).start();
        }
    }, [scale, translateX, translateY]);

    const handleZoomIn = () => {
        try { Vibration.vibrate(10); } catch {}
        setZoom(scaleVal.current + 0.7);
    };

    const handleZoomOut = () => {
        try { Vibration.vibrate(10); } catch {}
        setZoom(scaleVal.current - 0.7);
    };

    // İki parmak arası mesafe hesaplayıcı (Pinch)
    const calcDistance = (touches) => {
        const dx = touches[0].pageX - touches[1].pageX;
        const dy = touches[0].pageY - touches[1].pageY;
        return Math.hypot(dx, dy);
    };

    const panResponder = useMemo(() =>
        PanResponder.create({
            onStartShouldSetPanResponder: () => true,
            onMoveShouldSetPanResponder: () => true,
            onPanResponderGrant: (evt) => {
                const touches = evt.nativeEvent.touches;
                if (touches && touches.length === 2) {
                    lastDistance.current = calcDistance(touches);
                } else {
                    lastPan.current = { x: 0, y: 0 };

                    // Çift dokunma kontrolü (Double Tap to Zoom)
                    const now = Date.now();
                    if (now - lastTapTime.current < 280) {
                        try { Vibration.vibrate(15); } catch {}
                        if (scaleVal.current > 1.3) {
                            resetZoom();
                        } else {
                            setZoom(2.4);
                        }
                    }
                    lastTapTime.current = now;
                }
            },
            onPanResponderMove: (evt, gestureState) => {
                const touches = evt.nativeEvent.touches;

                if (touches && touches.length === 2) {
                    const dist = calcDistance(touches);
                    if (lastDistance.current > 0) {
                        const factor = dist / lastDistance.current;
                        const newScale = Math.min(Math.max(scaleVal.current * factor, 0.9), 4.5);
                        scaleVal.current = newScale;
                        scale.setValue(newScale);
                        setCurrentZoomLevel(Math.round(newScale * 10) / 10);
                    }
                    lastDistance.current = dist;
                } else if (touches && touches.length === 1 && scaleVal.current > 1.05) {
                    const dx = gestureState.dx - lastPan.current.x;
                    const dy = gestureState.dy - lastPan.current.y;
                    lastPan.current = { x: gestureState.dx, y: gestureState.dy };

                    panVal.current.x += dx;
                    panVal.current.y += dy;

                    translateX.setValue(panVal.current.x);
                    translateY.setValue(panVal.current.y);
                }
            },
            onPanResponderRelease: () => {
                lastDistance.current = 0;
                if (scaleVal.current < 1) {
                    resetZoom();
                }
            },
        })
    , [resetZoom, setZoom, scale, translateX, translateY]);

    return (
        <View style={styles.container}>
            <StatusBar hidden />

            {/* Üst Header Bar */}
            <View style={[
                styles.header, 
                { 
                    top: Math.max(insets.top, 14), 
                    left: Math.max(insets.left, 16) 
                }
            ]}>
                <TouchableOpacity 
                    onPress={() => navigation.goBack()} 
                    style={styles.backButton}
                    activeOpacity={0.7}
                >
                    <FontAwesome5 name="chevron-left" size={13} color="#E2E8F0" />
                </TouchableOpacity>
                <Text style={styles.headerTitle}>{t('screenshot.title')}</Text>

                <View style={styles.statusPill}>
                    <View style={[styles.statusDot, { backgroundColor: isConnected ? '#22C55E' : '#EF4444' }]} />
                    <Text style={styles.statusText}>{isConnected ? (t('home.status_connected') || 'Bağlı') : (t('home.status_disconnected') || 'Bağlantı Yok')}</Text>
                </View>

                {currentZoomLevel > 1 && (
                    <View style={styles.zoomBadge}>
                        <Text style={styles.zoomBadgeText}>{currentZoomLevel}x</Text>
                    </View>
                )}
            </View>

            {/* Sağ Üst Hızlı Zoom Kontrolleri */}
            {image && (
                <View style={[
                    styles.zoomControls, 
                    { 
                        top: Math.max(insets.top, 14), 
                        right: Math.max(insets.right, 16) 
                    }
                ]}>
                    <TouchableOpacity 
                        style={styles.zoomBtn} 
                        onPress={handleZoomIn}
                        activeOpacity={0.7}
                    >
                        <FontAwesome5 name="search-plus" size={14} color="#E2E8F0" />
                    </TouchableOpacity>

                    <TouchableOpacity 
                        style={styles.zoomBtn} 
                        onPress={handleZoomOut}
                        activeOpacity={0.7}
                    >
                        <FontAwesome5 name="search-minus" size={14} color="#E2E8F0" />
                    </TouchableOpacity>

                    {currentZoomLevel > 1 && (
                        <TouchableOpacity 
                            style={styles.zoomBtn} 
                            onPress={resetZoom}
                            activeOpacity={0.7}
                        >
                            <FontAwesome5 name="compress-arrows-alt" size={13} color="#38BDF8" />
                        </TouchableOpacity>
                    )}
                </View>
            )}

            {/* Ana Resim Görünümü (Tüm Ekranı Kaplayan & Zoomable) */}
            <View style={styles.viewport} {...panResponder.panHandlers}>
                {loading && !image ? (
                    <View style={styles.centerContainer}>
                        <ActivityIndicator size="large" color="#38BDF8" />
                        <Text style={styles.loadingText}>{t('screenshot.loading')}</Text>
                    </View>
                ) : image ? (
                    <Animated.View
                        style={[
                            styles.imageContainer,
                            {
                                transform: [
                                    { translateX: translateX },
                                    { translateY: translateY },
                                    { scale: scale },
                                ],
                            },
                        ]}
                    >
                        <Image
                            source={{ uri: image }}
                            style={styles.fullImage}
                            resizeMode="contain"
                            fadeDuration={0}
                        />
                    </Animated.View>
                ) : (
                    <View style={styles.centerContainer}>
                        <View style={styles.emptyIconBox}>
                            <FontAwesome5 name="desktop" size={28} color="#717684" />
                        </View>
                        <Text style={styles.placeholderText}>{t('screenshot.empty')}</Text>
                        <Text style={styles.placeholderSub}>{t('screenshot.empty_sub')}</Text>
                    </View>
                )}
            </View>

            {/* Alt Sağ Aksiyon Barı (Canlı Mod + Kaydet + Yenile) */}
            <View style={[
                styles.footer, 
                { 
                    bottom: Math.max(insets.bottom, 14), 
                    right: Math.max(insets.right, 16) 
                }
            ]}>
                <TouchableOpacity
                    style={[styles.secondaryActionBtn, autoRefresh && styles.liveBtnActive]}
                    onPress={toggleAutoRefresh}
                    activeOpacity={0.8}
                >
                    <View style={[styles.liveDot, { backgroundColor: autoRefresh ? '#22C55E' : '#717684' }]} />
                    <Text style={[styles.secondaryActionText, autoRefresh && { color: '#FFFFFF' }]}>
                        {t('screenshot.live')}
                    </Text>
                </TouchableOpacity>

                {image && (
                    <TouchableOpacity
                        style={styles.secondaryActionBtn}
                        onPress={handleSaveScreenshot}
                        disabled={saving}
                        activeOpacity={0.8}
                    >
                        {saving ? (
                            <ActivityIndicator size="small" color="#E2E8F0" />
                        ) : (
                            <>
                                <FontAwesome5 name="download" size={12} color="#E2E8F0" style={{ marginRight: 7 }} />
                                <Text style={styles.secondaryActionText}>{t('screenshot.save')}</Text>
                            </>
                        )}
                    </TouchableOpacity>
                )}

                <TouchableOpacity
                    style={[styles.captureButton, loading && styles.disabledButton]}
                    onPress={() => fetchScreenshot(baseUrl, false)}
                    disabled={loading}
                    activeOpacity={0.8}
                >
                    {loading ? (
                        <ActivityIndicator size="small" color="#080808" />
                    ) : (
                        <>
                            <FontAwesome5 name="sync-alt" size={13} color="#080808" style={{ marginRight: 8 }} />
                            <Text style={styles.captureButtonText}>{t('screenshot.button')}</Text>
                        </>
                    )}
                </TouchableOpacity>
            </View>
        </View>
    );
};

const styles = StyleSheet.create({
    container: {
        flex: 1,
        backgroundColor: '#050507',
    },
    header: {
        position: 'absolute',
        zIndex: 20,
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: 'rgba(26, 27, 32, 0.88)',
        borderRadius: 16,
        paddingHorizontal: 10,
        paddingVertical: 7,
        gap: 10,
    },
    backButton: {
        width: 30,
        height: 30,
        borderRadius: 9,
        backgroundColor: '#27282F',
        justifyContent: 'center',
        alignItems: 'center',
        marginRight: 4,
    },
    headerTitle: {
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 14,
        color: '#FFFFFF',
    },
    statusPill: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        paddingHorizontal: 10,
        height: 28,
        borderRadius: 8,
        gap: 6,
    },
    statusDot: {
        width: 6,
        height: 6,
        borderRadius: 3,
    },
    statusText: {
        fontSize: 11,
        fontFamily: 'PlusJakartaSans_500Medium',
        color: '#9CA0AC',
    },
    zoomBadge: {
        backgroundColor: '#38BDF8',
        paddingHorizontal: 8,
        paddingVertical: 3,
        borderRadius: 6,
    },
    zoomBadgeText: {
        color: '#080808',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 11,
    },
    zoomControls: {
        position: 'absolute',
        zIndex: 20,
        flexDirection: 'row',
        backgroundColor: 'rgba(26, 27, 32, 0.88)',
        borderRadius: 14,
        padding: 4,
        gap: 4,
    },
    zoomBtn: {
        width: 36,
        height: 36,
        borderRadius: 10,
        backgroundColor: '#22232A',
        justifyContent: 'center',
        alignItems: 'center',
    },
    viewport: {
        flex: 1,
        width: '100%',
        height: '100%',
        justifyContent: 'center',
        alignItems: 'center',
        overflow: 'hidden',
    },
    imageContainer: {
        width: '100%',
        height: '100%',
        justifyContent: 'center',
        alignItems: 'center',
    },
    fullImage: {
        width: '100%',
        height: '100%',
    },
    centerContainer: {
        flex: 1,
        alignItems: 'center',
        justifyContent: 'center',
    },
    emptyIconBox: {
        width: 58,
        height: 58,
        borderRadius: 18,
        backgroundColor: '#1E1F24',
        alignItems: 'center',
        justifyContent: 'center',
        marginBottom: 12,
    },
    loadingText: {
        color: '#E2E8F0',
        marginTop: 12,
        fontFamily: 'PlusJakartaSans_500Medium',
        fontSize: 13,
    },
    placeholderText: {
        color: '#E2E8F0',
        fontFamily: 'PlusJakartaSans_600SemiBold',
        fontSize: 15,
        marginBottom: 4,
    },
    placeholderSub: {
        color: '#717684',
        fontFamily: 'PlusJakartaSans_400Regular',
        fontSize: 12,
    },
    footer: {
        position: 'absolute',
        zIndex: 20,
        flexDirection: 'row',
        alignItems: 'center',
        gap: 8,
    },
    secondaryActionBtn: {
        backgroundColor: 'rgba(30, 31, 36, 0.92)',
        flexDirection: 'row',
        paddingHorizontal: 14,
        height: 42,
        borderRadius: 12,
        justifyContent: 'center',
        alignItems: 'center',
    },
    liveBtnActive: {
        backgroundColor: 'rgba(34, 197, 94, 0.2)',
    },
    liveDot: {
        width: 7,
        height: 7,
        borderRadius: 3.5,
        marginRight: 7,
    },
    secondaryActionText: {
        color: '#E2E8F0',
        fontFamily: 'PlusJakartaSans_600SemiBold',
        fontSize: 12.5,
    },
    captureButton: {
        backgroundColor: '#FFFFFF',
        flexDirection: 'row',
        paddingHorizontal: 16,
        height: 42,
        borderRadius: 12,
        justifyContent: 'center',
        alignItems: 'center',
        shadowColor: '#000',
        shadowOffset: { width: 0, height: 4 },
        shadowOpacity: 0.3,
        shadowRadius: 6,
        elevation: 6,
    },
    captureButtonText: {
        color: '#080808',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 13,
    },
    disabledButton: {
        backgroundColor: '#27282F',
        opacity: 0.6,
    },
});

export default ScreenShotScreen;
