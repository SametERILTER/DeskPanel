import React, { useState } from 'react';
import { View, Text, StyleSheet, TouchableOpacity, TextInput, Alert, ScrollView, Vibration } from 'react-native';
import { StatusBar } from 'expo-status-bar';
import { FontAwesome5 } from '@expo/vector-icons';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useTranslation } from 'react-i18next';
import { usePcConnection } from '../../hooks/usePcConnection';
import { authFetch } from '../../utils/api';

const PRESETS = [15, 30, 45, 60, 90, 120];

const PowerScreen = ({ navigation }) => {
    const insets = useSafeAreaInsets();
    const { t } = useTranslation();
    const { ipAddress, port, token, isConnected } = usePcConnection(navigation);
    const [minutes, setMinutes] = useState('60');

    const adjustMinutes = (delta) => {
        try { Vibration.vibrate(8); } catch {}
        const current = parseInt(minutes, 10) || 0;
        const nextVal = Math.max(5, Math.min(720, current + delta));
        setMinutes(nextVal.toString());
    };

    const formatDuration = (mins) => {
        const num = parseInt(mins, 10);
        if (isNaN(num) || num <= 0) return '';
        const h = Math.floor(num / 60);
        const m = num % 60;
        if (h === 0) return `${m} ${t('power.min_short')}`;
        if (m === 0) return `${h} ${t('power.hour_short')}`;
        return t('power.hours_min_short', { h, m });
    };

    const getEstimatedTime = (mins) => {
        const num = parseInt(mins, 10);
        if (isNaN(num) || num <= 0) return null;
        const target = new Date(Date.now() + num * 60 * 1000);
        const hours = target.getHours().toString().padStart(2, '0');
        const m = target.getMinutes().toString().padStart(2, '0');
        return `${hours}:${m}`;
    };

    const estimatedTime = getEstimatedTime(minutes);

    const handlePowerAction = (endpoint, label) => {
        Alert.alert(
            t('power.confirm_title', { action: label }),
            t('power.confirm_desc', { action: label }),
            [
                { text: t('power.cancel'), style: 'cancel' },
                {
                    text: t('power.yes_confirm'),
                    onPress: async () => {
                        try {
                            const res = await authFetch(`http://${ipAddress}:${port}${endpoint}`, { method: 'GET' }, token);
                            if (res.ok) {
                                Alert.alert(t('power.success'), t('power.action_sent', { action: label }));
                            } else {
                                Alert.alert(t('deck.error'), t('power.action_err', { action: label }));
                            }
                        } catch (e) {
                            Alert.alert(t('deck.error'), t('power.action_err', { action: label }));
                        }
                    }
                }
            ]
        );
    };

    const handleInstantShutdown = () => {
        Alert.alert(
            t('power.warn_title'),
            t('power.warn_desc'),
            [
                { text: t('power.cancel'), style: 'cancel' },
                { 
                    text: t('power.yes_shutdown'), 
                    style: 'destructive',
                    onPress: async () => {
                        try {
                            await authFetch(`http://${ipAddress}:${port}/shutdown`, { method: 'GET' }, token);
                            Alert.alert(t('power.success'), t('power.shut_sent'));
                        } catch (e) {
                            Alert.alert(t('deck.error'), t('power.shut_err'));
                        }
                    }
                }
            ]
        );
    };

    const handleScheduledShutdown = async () => {
        if (!minutes || isNaN(minutes) || parseInt(minutes) <= 0) {
            Alert.alert(t('deck.error'), t('power.invalid_min'));
            return;
        }

        try {
            const url = `http://${ipAddress}:${port}/shutdown-timer?minutes=${minutes}`;
            const response = await authFetch(url, { method: 'GET' }, token);
            if (response.ok) {
                Alert.alert(t('power.success'), t('power.timer_set', { minutes }));
            } else {
                Alert.alert(t('deck.error'), t('power.timer_err'));
            }
        } catch (e) {
            Alert.alert(t('deck.error'), t('power.timer_send_err'));
        }
    };

    const handleAbortShutdown = async () => {
        try {
            const response = await authFetch(`http://${ipAddress}:${port}/shutdown-abort`, { method: 'GET' }, token);
            if (response.ok) {
                Alert.alert(t('power.aborted'), t('power.abort_success'));
            } else {
                Alert.alert(t('deck.error'), t('power.abort_err'));
            }
        } catch (e) {
            Alert.alert(t('deck.error'), t('power.abort_send_err'));
        }
    };

    return (
        <View style={styles.container}>
            <StatusBar style="light" />

            {/* Üst Başlık */}
            <View style={[styles.header, { paddingTop: Math.max(insets.top, 20) + 20, paddingBottom: 16 }]}>
                <View style={styles.headerLeft}>
                    <TouchableOpacity 
                        onPress={() => navigation.goBack()} 
                        style={styles.backButton}
                        activeOpacity={0.7}
                    >
                        <FontAwesome5 name="chevron-left" size={15} color="#E2E8F0" />
                    </TouchableOpacity>
                    <Text style={styles.headerTitle}>{t('power.title')}</Text>
                </View>
                <View style={styles.statusPill}>
                    <View style={[styles.statusDot, { backgroundColor: isConnected ? '#22C55E' : '#EF4444' }]} />
                    <Text style={styles.statusText}>{isConnected ? (t('home.status_connected') || 'Bağlı') : (t('home.status_disconnected') || 'Bağlantı Yok')}</Text>
                </View>
            </View>

            <ScrollView 
                contentContainerStyle={[
                    styles.content, 
                    { paddingBottom: Math.max(insets.bottom, 16) + 30 }
                ]}
                showsVerticalScrollIndicator={false}
            >
                {/* ANINDA KAPATMA */}
                <Text style={styles.sectionTitle}>{t('power.instant_title')}</Text>
                <TouchableOpacity 
                    style={styles.dangerCard} 
                    onPress={handleInstantShutdown}
                    activeOpacity={0.7}
                >
                    <View style={styles.dangerIconBox}>
                        <FontAwesome5 name="power-off" size={18} color="#EF4444" />
                    </View>
                    <View style={styles.btnTextCol}>
                        <Text style={styles.btnTitle}>{t('power.instant_btn')}</Text>
                        <Text style={styles.btnSub}>{t('power.instant_sub')}</Text>
                    </View>
                </TouchableOpacity>

                {/* DİĞER GÜÇ SEÇENEKLERİ */}
                <Text style={styles.sectionTitle}>{t('power.other_actions')}</Text>
                <View style={styles.actionsGrid}>
                    {[
                        { endpoint: '/restart', icon: 'redo', color: '#60A5FA', title: t('power.restart_btn'), sub: t('power.restart_sub') },
                        { endpoint: '/sleep', icon: 'moon', color: '#A78BFA', title: t('power.sleep_btn'), sub: t('power.sleep_sub') },
                        { endpoint: '/hibernate', icon: 'snowflake', color: '#38BDF8', title: t('power.hibernate_btn'), sub: t('power.hibernate_sub') },
                        { endpoint: '/logoff', icon: 'sign-out-alt', color: '#F59E0B', title: t('power.logoff_btn'), sub: t('power.logoff_sub') },
                    ].map((act) => (
                        <TouchableOpacity
                            key={act.endpoint}
                            style={styles.actionGridCard}
                            onPress={() => handlePowerAction(act.endpoint, act.title)}
                            activeOpacity={0.7}
                        >
                            <View style={styles.actionGridIconBox}>
                                <FontAwesome5 name={act.icon} size={16} color={act.color} />
                            </View>
                            <Text style={styles.actionGridTitle} numberOfLines={1}>{act.title}</Text>
                            <Text style={styles.actionGridSub} numberOfLines={2}>{act.sub}</Text>
                        </TouchableOpacity>
                    ))}
                </View>

                {/* SÜRELİ KAPATMA */}
                <Text style={styles.sectionTitle}>{t('power.timer_title')}</Text>
                <View style={styles.card}>
                    {/* Stepper ve Zaman Göstergesi */}
                    <View style={styles.stepperContainer}>
                        <TouchableOpacity 
                            style={styles.stepBtn}
                            onPress={() => adjustMinutes(-15)}
                            activeOpacity={0.7}
                        >
                            <FontAwesome5 name="minus" size={14} color="#E2E8F0" />
                        </TouchableOpacity>

                        <View style={styles.timeCenter}>
                            <View style={styles.timeNumberRow}>
                                <TextInput
                                    style={styles.bigTimeInput}
                                     value={minutes}
                                     onChangeText={(val) => setMinutes(val.replace(/[^0-9]/g, ''))}
                                     keyboardType="numeric"
                                     maxLength={3}
                                     placeholder="0"
                                     placeholderTextColor="#555966"
                                     selectTextOnFocus
                                 />
                                 <Text style={styles.bigTimeUnit}>{t('power.min_short')}</Text>
                            </View>
                            {formatDuration(minutes) ? (
                                <Text style={styles.durationSubText}>{formatDuration(minutes)}</Text>
                            ) : null}
                        </View>

                        <TouchableOpacity 
                            style={styles.stepBtn}
                            onPress={() => adjustMinutes(15)}
                            activeOpacity={0.7}
                        >
                            <FontAwesome5 name="plus" size={14} color="#E2E8F0" />
                        </TouchableOpacity>
                    </View>

                    {/* Tahmini Kapanış Saati */}
                    {estimatedTime && (
                        <View style={styles.estimatedBox}>
                            <Text style={styles.estimatedText}>
                                {t('power.est_shutdown')}<Text style={styles.estimatedTimeBold}>~{estimatedTime}</Text>
                            </Text>
                        </View>
                    )}

                    {/* Hızlı Süre Seçenekleri (Presets) */}
                    <View style={styles.presetsGrid}>
                        {PRESETS.map((val) => {
                            const isSelected = parseInt(minutes, 10) === val;
                            return (
                                <TouchableOpacity
                                    key={val}
                                    style={[styles.presetChip, isSelected && styles.presetChipActive]}
                                    onPress={() => {
                                        try { Vibration.vibrate(8); } catch {}
                                        setMinutes(val.toString());
                                    }}
                                    activeOpacity={0.7}
                                >
                                    <Text style={[styles.presetText, isSelected && styles.presetTextActive]}>
                                        {formatDuration(val)}
                                    </Text>
                                </TouchableOpacity>
                            );
                        })}
                    </View>
                    
                    <TouchableOpacity 
                        style={styles.primaryBtn} 
                        onPress={handleScheduledShutdown}
                        activeOpacity={0.8}
                    >
                        <FontAwesome5 name="clock" size={16} color="#080808" style={styles.btnIcon} />
                        <View style={styles.btnTextCol}>
                            <Text style={[styles.btnTitle, { color: '#080808' }]}>
                                {t('power.timer_btn')} {minutes ? `(${minutes} ${t('power.min_short')})` : ''}
                            </Text>
                            <Text style={[styles.btnSub, { color: '#4B5563' }]}>{t('power.timer_sub')}</Text>
                        </View>
                    </TouchableOpacity>
                </View>

                {/* İPTAL ETME */}
                <Text style={styles.sectionTitle}>{t('power.abort_title')}</Text>
                <TouchableOpacity 
                    style={styles.secondaryCard} 
                    onPress={handleAbortShutdown}
                    activeOpacity={0.75}
                >
                    <View style={styles.secondaryIconBox}>
                        <FontAwesome5 name="times-circle" size={18} color="#9CA0AC" />
                    </View>
                    <View style={styles.btnTextCol}>
                        <Text style={styles.btnTitle}>{t('power.abort_btn')}</Text>
                        <Text style={styles.btnSub}>{t('power.abort_sub')}</Text>
                    </View>
                </TouchableOpacity>
            </ScrollView>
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
        paddingHorizontal: 20,
        backgroundColor: '#080808',
        zIndex: 10,
    },
    backButton: {
        width: 38,
        height: 38,
        borderRadius: 12,
        backgroundColor: '#1E1F24',
        justifyContent: 'center',
        alignItems: 'center',
    },
    headerLeft: {
        flexDirection: 'row',
        alignItems: 'center',
        gap: 14,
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
    headerTitle: {
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 18,
        letterSpacing: -0.3,
    },
    content: {
        paddingHorizontal: 18,
        paddingTop: 10,
    },
    sectionTitle: {
        color: '#717684',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 11,
        letterSpacing: 1.2,
        marginLeft: 2,
        marginBottom: 10,
        textTransform: 'uppercase',
    },
    card: {
        backgroundColor: '#1E1F24',
        borderRadius: 24,
        padding: 14,
        marginBottom: 20,
    },
    dangerCard: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        padding: 14,
        borderRadius: 24,
        marginBottom: 20,
    },
    dangerIconBox: {
        width: 44,
        height: 44,
        borderRadius: 10,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
        marginRight: 14,
    },
    actionsGrid: {
        flexDirection: 'row',
        flexWrap: 'wrap',
        justifyContent: 'space-between',
        rowGap: 10,
        marginBottom: 20,
    },
    actionGridCard: {
        width: '48.5%',
        backgroundColor: '#1E1F24',
        borderRadius: 24,
        padding: 14,
    },
    actionGridIconBox: {
        width: 38,
        height: 38,
        borderRadius: 10,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
        marginBottom: 10,
    },
    actionGridTitle: {
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 14,
        color: '#FFFFFF',
        marginBottom: 2,
    },
    actionGridSub: {
        fontFamily: 'PlusJakartaSans_400Regular',
        fontSize: 11.5,
        color: '#9CA0AC',
        lineHeight: 15,
    },
    primaryBtn: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#FFFFFF',
        padding: 14,
        borderRadius: 10,
    },
    secondaryCard: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        padding: 14,
        borderRadius: 24,
        marginBottom: 20,
    },
    secondaryIconBox: {
        width: 44,
        height: 44,
        borderRadius: 10,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
        marginRight: 14,
    },
    btnIcon: {
        marginRight: 14,
        marginLeft: 6,
    },
    btnTextCol: {
        flex: 1,
    },
    btnTitle: {
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 15,
        color: '#FFFFFF',
        marginBottom: 2,
    },
    btnSub: {
        fontFamily: 'PlusJakartaSans_400Regular',
        fontSize: 12,
        color: '#9CA0AC',
    },
    stepperContainer: {
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'space-between',
        backgroundColor: '#27282F',
        borderRadius: 20,
        paddingHorizontal: 10,
        paddingVertical: 10,
        marginBottom: 10,
    },
    stepBtn: {
        width: 44,
        height: 44,
        borderRadius: 10,
        backgroundColor: '#1E1F24',
        alignItems: 'center',
        justifyContent: 'center',
    },
    timeCenter: {
        alignItems: 'center',
        justifyContent: 'center',
    },
    timeNumberRow: {
        flexDirection: 'row',
        alignItems: 'baseline',
    },
    bigTimeInput: {
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 34,
        textAlign: 'center',
        minWidth: 50,
        padding: 0,
        margin: 0,
    },
    bigTimeUnit: {
        color: '#9CA0AC',
        fontFamily: 'PlusJakartaSans_600SemiBold',
        fontSize: 16,
        marginLeft: 4,
    },
    durationSubText: {
        color: '#717684',
        fontFamily: 'PlusJakartaSans_500Medium',
        fontSize: 12,
        marginTop: 2,
    },
    estimatedBox: {
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'center',
        backgroundColor: '#27282F',
        borderRadius: 12,
        paddingVertical: 8,
        paddingHorizontal: 12,
        marginBottom: 12,
    },
    estimatedText: {
        color: '#9CA0AC',
        fontFamily: 'PlusJakartaSans_500Medium',
        fontSize: 12,
    },
    estimatedTimeBold: {
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_700Bold',
    },
    presetsGrid: {
        flexDirection: 'row',
        flexWrap: 'wrap',
        gap: 8,
        marginBottom: 14,
        justifyContent: 'space-between',
    },
    presetChip: {
        width: '31%',
        height: 38,
        backgroundColor: '#27282F',
        borderRadius: 10,
        alignItems: 'center',
        justifyContent: 'center',
    },
    presetChipActive: {
        backgroundColor: '#FFFFFF',
    },
    presetText: {
        color: '#9CA0AC',
        fontFamily: 'PlusJakartaSans_600SemiBold',
        fontSize: 12,
    },
    presetTextActive: {
        color: '#080808',
        fontFamily: 'PlusJakartaSans_700Bold',
    },
});

export default PowerScreen;
