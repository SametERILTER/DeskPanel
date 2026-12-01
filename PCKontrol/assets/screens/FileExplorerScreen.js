import React, { useState, useEffect, useRef } from 'react';
import {
    View,
    Text,
    StyleSheet,
    TouchableOpacity,
    FlatList,
    Alert,
    ActivityIndicator,
    Platform,
    Share,
    Modal,
    TextInput,
} from 'react-native';
import { FontAwesome5 } from '@expo/vector-icons';
import AsyncStorage from '@react-native-async-storage/async-storage';
import * as FileSystem from 'expo-file-system/legacy';
import { StatusBar } from 'expo-status-bar';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { useTranslation } from 'react-i18next';
import { usePcConnection } from '../../hooks/usePcConnection';
import { authFetch, getAuthHeaders, encryptUrlQuery } from '../../utils/api';
import { decryptBytes, base64ToBytes, bytesToBase64 } from '../../utils/crypto';

const DOWNLOAD_DIR_KEY = '@download_dir_uri';

const FileExplorerScreen = ({ navigation }) => {
    const insets = useSafeAreaInsets();
    const { t } = useTranslation();
    const { baseUrl, token, isConnected, isLoaded } = usePcConnection(navigation);
    const [currentPath, setCurrentPath] = useState('');
    const [items, setItems] = useState([]);
    const [loading, setLoading] = useState(false);

    // Çoklu seçim modu, arama, limit uyarısı ve yeniden adlandırma
    const [selectMode, setSelectMode] = useState(false);
    const [selectedPaths, setSelectedPaths] = useState([]);
    const [searchQuery, setSearchQuery] = useState('');
    const [truncatedTotal, setTruncatedTotal] = useState(null);
    const [renameItemTarget, setRenameItemTarget] = useState(null);
    const [renameValue, setRenameValue] = useState('');
    const [renaming, setRenaming] = useState(false);

    // Üst bar indirme durumu (tek veya çoklu dosya)
    const [downloadState, setDownloadState] = useState({
        status: 'idle', // 'idle' | 'downloading' | 'done' | 'error'
        currentName: '',
        currentIndex: 0,
        totalCount: 0,
        progress: 0,
        bytesWritten: 0,
        bytesTotal: 0,
    });

    const queueRef = useRef([]);
    const isDownloadingRef = useRef(false);
    const totalQueuedRef = useRef(0);
    const completedCountRef = useRef(0);
    const activeDownloadRef = useRef(null);
    const cancelledRef = useRef(false);

    useEffect(() => {
        if (!isLoaded) return;
        if (baseUrl) {
            if (currentPath === '') {
                fetchDrives(baseUrl);
            }
        } else {
            Alert.alert(t('files.conn_err'), t('files.conn_err_desc'));
        }
    }, [baseUrl, isLoaded]);

    const fetchDrives = async (url) => {
        setLoading(true);
        setSelectMode(false);
        setSelectedPaths([]);
        setSearchQuery('');
        setTruncatedTotal(null);
        try {
            const res = await authFetch(`${url}/drives`, {}, token);
            if (res.ok) {
                const data = await res.json();
                const mappedDrives = data.map(d => ({
                    name: d,
                    isDir: true,
                    isDrive: true,
                    size: 0,
                    modTime: ''
                }));
                setItems(mappedDrives);
            }
        } catch (error) {
            console.error(error);
            Alert.alert(t('deck.error'), t('files.read_drives_err'));
        } finally {
            setLoading(false);
        }
    };

    const fetchDir = async (path, url = baseUrl) => {
        if (!path) {
            fetchDrives(url);
            return;
        }
        setLoading(true);
        setSelectMode(false);
        setSelectedPaths([]);
        setSearchQuery('');
        setTruncatedTotal(null);
        try {
            const res = await authFetch(`${url}/list-dir?path=${encodeURIComponent(path)}`, {}, token);
            if (res.ok) {
                const isTruncated = res.headers?.get?.('X-List-Truncated') === '1';
                const totalStr = res.headers?.get?.('X-Total-Count');
                setTruncatedTotal(isTruncated ? (parseInt(totalStr, 10) || 500) : null);

                const data = await res.json();
                const sortedData = (data || []).sort((a, b) => {
                    if (a.isDir && !b.isDir) return -1;
                    if (!a.isDir && b.isDir) return 1;
                    return a.name.localeCompare(b.name);
                });
                setItems(sortedData);
                setCurrentPath(path);
            } else {
                throw new Error('Okuma hatası');
            }
        } catch (error) {
            console.error(error);
            Alert.alert(t('deck.error'), t('files.read_folder_err'));
        } finally {
            setLoading(false);
        }
    };

    const getFullPath = (item) => {
        if (item.isDrive) return item.name;
        return currentPath.endsWith('\\')
            ? currentPath + item.name
            : currentPath + '\\' + item.name;
    };

    const handleItemPress = (item) => {
        if (selectMode && !item.isDir && !item.isDrive) {
            const fullPath = getFullPath(item);
            setSelectedPaths(prev =>
                prev.includes(fullPath)
                    ? prev.filter(p => p !== fullPath)
                    : [...prev, fullPath]
            );
            return;
        }

        if (item.isDir || item.isDrive) {
            const newPath = getFullPath(item);
            fetchDir(newPath);
        } else {
            openFile(getFullPath(item));
        }
    };

    const openFile = async (path) => {
        try {
            const res = await authFetch(`${baseUrl}/open-path?path=${encodeURIComponent(path)}`, {}, token);
            if (!res.ok) throw new Error('Açılamadı');
        } catch (e) {
            Alert.alert(t('deck.error'), t('files.open_file_err'));
        }
    };

    const goUp = () => {
        if (!currentPath) return;
        if (currentPath.length <= 3 && currentPath.endsWith(':\\')) {
            setCurrentPath('');
            fetchDrives(baseUrl);
            return;
        }

        let parts = currentPath.split('\\');
        parts.pop();
        let newPath = parts.join('\\');
        if (newPath.length === 2 && newPath[1] === ':') {
            newPath += '\\';
        }

        if (!newPath) {
            setCurrentPath('');
            fetchDrives(baseUrl);
        } else {
            fetchDir(newPath);
        }
    };

    const deleteItem = (item) => {
        const fullPath = getFullPath(item);

        Alert.alert(
            t('files.warning'),
            t('files.delete_confirm', {
                name: item.name,
                type: item.isDir ? t('files.folder_acc') : t('files.file_acc')
            }),
            [
                { text: t('files.cancel'), style: 'cancel' },
                {
                    text: t('files.delete'),
                    style: 'destructive',
                    onPress: async () => {
                        try {
                            const res = await authFetch(`${baseUrl}/delete-file?path=${encodeURIComponent(fullPath)}`, {}, token);
                            if (res.ok) {
                                fetchDir(currentPath);
                            } else {
                                throw new Error('Silinemedi');
                            }
                        } catch (error) {
                            Alert.alert(t('deck.error'), t('files.delete_err'));
                        }
                    }
                }
            ]
        );
    };

    const openRenameModal = (item) => {
        setRenameItemTarget(item);
        setRenameValue(item.name);
    };

    const handleRenameSubmit = async () => {
        const trimmed = renameValue.trim();
        if (!renameItemTarget || !trimmed || renaming) return;
        if (trimmed === renameItemTarget.name) {
            setRenameItemTarget(null);
            return;
        }
        setRenaming(true);
        try {
            const fullPath = getFullPath(renameItemTarget);
            const res = await authFetch(
                `${baseUrl}/rename-file?path=${encodeURIComponent(fullPath)}&newName=${encodeURIComponent(trimmed)}`,
                {},
                token
            );
            if (!res.ok) throw new Error('Rename failed');
            setRenameItemTarget(null);
            fetchDir(currentPath);
        } catch {
            Alert.alert(t('deck.error'), t('files.rename_err'));
        } finally {
            setRenaming(false);
        }
    };

    const getAndroidDownloadDir = async () => {
        let dirUri = await AsyncStorage.getItem(DOWNLOAD_DIR_KEY);
        if (!dirUri) {
            const perm = await FileSystem.StorageAccessFramework.requestDirectoryPermissionsAsync();
            if (perm.granted) {
                dirUri = perm.directoryUri;
                await AsyncStorage.setItem(DOWNLOAD_DIR_KEY, dirUri);
            }
        }
        return dirUri;
    };

    const saveDownloadedFile = async (cacheUri, fileName) => {
        if (Platform.OS === 'android' && FileSystem.StorageAccessFramework) {
            let dirUri = await getAndroidDownloadDir();
            if (dirUri) {
                try {
                    const base64 = await FileSystem.readAsStringAsync(cacheUri, {
                        encoding: FileSystem.EncodingType.Base64,
                    });
                    const destUri = await FileSystem.StorageAccessFramework.createFileAsync(
                        dirUri,
                        fileName,
                        'application/octet-stream'
                    );
                    await FileSystem.writeAsStringAsync(destUri, base64, {
                        encoding: FileSystem.EncodingType.Base64,
                    });
                    await FileSystem.deleteAsync(cacheUri, { idempotent: true });
                    return destUri;
                } catch {
                    await AsyncStorage.removeItem(DOWNLOAD_DIR_KEY);
                }
            }
        }

        const docUri = `${FileSystem.documentDirectory}${Date.now()}_${fileName}`;
        await FileSystem.moveAsync({ from: cacheUri, to: docUri });
        if (Platform.OS === 'ios') {
            Share.share({ url: docUri }).catch(() => {});
        }
        return docUri;
    };

    const processDownloadQueue = async () => {
        if (isDownloadingRef.current) return;
        isDownloadingRef.current = true;
        cancelledRef.current = false;

        let hadError = false;

        while (queueRef.current.length > 0 && !cancelledRef.current) {
            const nextFile = queueRef.current.shift();
            const currentIndex = completedCountRef.current + 1;
            const totalCount = totalQueuedRef.current;

            setDownloadState({
                status: 'downloading',
                currentName: nextFile.name,
                currentIndex,
                totalCount,
                progress: 0,
                bytesWritten: 0,
                bytesTotal: nextFile.size || 0,
            });

            const safeName = nextFile.name.replace(/[^a-zA-Z0-9._-]/g, '_');
            const cacheUri = `${FileSystem.cacheDirectory}dl_${Date.now()}_${safeName}`;
            const rawDownloadUrl = `${baseUrl}/download?path=${encodeURIComponent(nextFile.path)}`;
            const downloadUrl = token ? encryptUrlQuery(rawDownloadUrl, token) : rawDownloadUrl;
            const encryptBody = Boolean(token) && (nextFile.size || 0) <= 15 * 1024 * 1024;
            const dlHeaders = getAuthHeaders(token, token ? {
                'X-Encrypted': '1',
                ...(encryptBody ? { 'X-Encrypt-Body': '1' } : {}),
            } : {});

            try {
                const resumable = FileSystem.createDownloadResumable(
                    downloadUrl,
                    cacheUri,
                    { headers: dlHeaders },
                    ({ totalBytesWritten, totalBytesExpectedToWrite }) => {
                        const expected = totalBytesExpectedToWrite > 0 ? totalBytesExpectedToWrite : (nextFile.size || 0);
                        const ratio = expected > 0 ? Math.min(1, totalBytesWritten / expected) : 0;
                        setDownloadState(prev => ({
                            ...prev,
                            totalCount: totalQueuedRef.current,
                            progress: ratio,
                            bytesWritten: totalBytesWritten,
                            bytesTotal: expected,
                        }));
                    }
                );

                activeDownloadRef.current = resumable;
                const result = await resumable.downloadAsync();
                activeDownloadRef.current = null;

                if (cancelledRef.current) {
                    await FileSystem.deleteAsync(cacheUri, { idempotent: true });
                    break;
                }

                if (!result || result.status < 200 || result.status >= 300) {
                    throw new Error(`HTTP ${result?.status || 0}`);
                }

                if (encryptBody) {
                    const encB64 = await FileSystem.readAsStringAsync(result.uri, {
                        encoding: FileSystem.EncodingType.Base64,
                    });
                    const plainBytes = decryptBytes(token, base64ToBytes(encB64));
                    await FileSystem.writeAsStringAsync(result.uri, bytesToBase64(plainBytes), {
                        encoding: FileSystem.EncodingType.Base64,
                    });
                }

                await saveDownloadedFile(result.uri, nextFile.name);
                completedCountRef.current += 1;
            } catch (err) {
                activeDownloadRef.current = null;
                await FileSystem.deleteAsync(cacheUri, { idempotent: true }).catch(() => {});
                if (!cancelledRef.current) {
                    console.error('Download error:', err);
                    hadError = true;
                }
            }
        }

        isDownloadingRef.current = false;

        if (cancelledRef.current) {
            setDownloadState({
                status: 'idle',
                currentName: '',
                currentIndex: 0,
                totalCount: 0,
                progress: 0,
                bytesWritten: 0,
                bytesTotal: 0,
            });
            return;
        }

        const savedCount = completedCountRef.current;
        setDownloadState(prev => ({
            ...prev,
            status: hadError && savedCount === 0 ? 'error' : 'done',
            progress: hadError && savedCount === 0 ? 0 : 1,
            totalCount: savedCount > 0 ? savedCount : prev.totalCount,
        }));
    };

    const enqueueDownloads = (fileList) => {
        if (!baseUrl || fileList.length === 0) return;

        if (!isDownloadingRef.current) {
            totalQueuedRef.current = 0;
            completedCountRef.current = 0;
        }

        queueRef.current.push(...fileList);
        totalQueuedRef.current += fileList.length;

        processDownloadQueue();
    };

    const handleSingleDownload = (item) => {
        enqueueDownloads([{
            path: getFullPath(item),
            name: item.name,
            size: item.size || 0,
        }]);
    };

    const handleDownloadSelected = () => {
        const selectedFiles = items
            .filter(item => !item.isDir && !item.isDrive && selectedPaths.includes(getFullPath(item)))
            .map(item => ({
                path: getFullPath(item),
                name: item.name,
                size: item.size || 0,
            }));

        if (selectedFiles.length === 0) return;
        setSelectMode(false);
        setSelectedPaths([]);
        enqueueDownloads(selectedFiles);
    };

    const dismissOrCancelDownload = async () => {
        if (downloadState.status === 'downloading') {
            cancelledRef.current = true;
            queueRef.current = [];
            try {
                await activeDownloadRef.current?.cancelAsync();
            } catch {}
        } else {
            setDownloadState({
                status: 'idle',
                currentName: '',
                currentIndex: 0,
                totalCount: 0,
                progress: 0,
                bytesWritten: 0,
                bytesTotal: 0,
            });
        }
    };

    const formatBytes = (bytes, decimals = 1) => {
        if (!+bytes) return '0 B';
        const k = 1024;
        const dm = decimals < 0 ? 0 : decimals;
        const sizes = ['B', 'KB', 'MB', 'GB', 'TB'];
        const i = Math.floor(Math.log(bytes) / Math.log(k));
        return `${parseFloat((bytes / Math.pow(k, i)).toFixed(dm))} ${sizes[i]}`;
    };

    const hasFilesInDir = currentPath !== '' && items.some(i => !i.isDir && !i.isDrive);

    const renderItem = ({ item }) => {
        let iconName = 'file';
        let iconColor = '#717684';

        if (item.isDrive) {
            iconName = 'hdd';
            iconColor = '#60A5FA';
        } else if (item.isDir) {
            iconName = 'folder';
            iconColor = '#F59E0B';
        } else {
            const ext = item.name.split('.').pop().toLowerCase();
            if (['png', 'jpg', 'jpeg', 'gif'].includes(ext)) { iconName = 'file-image'; iconColor = '#EC4899'; }
            else if (['mp4', 'avi', 'mkv'].includes(ext)) { iconName = 'file-video'; iconColor = '#8B5CF6'; }
            else if (['mp3', 'wav'].includes(ext)) { iconName = 'file-audio'; iconColor = '#3B82F6'; }
            else if (['pdf'].includes(ext)) { iconName = 'file-pdf'; iconColor = '#EF4444'; }
            else if (['txt', 'md', 'doc', 'docx'].includes(ext)) { iconName = 'file-alt'; iconColor = '#06B6D4'; }
            else if (['zip', 'rar', '7z'].includes(ext)) { iconName = 'file-archive'; iconColor = '#F97316'; }
            else if (['exe', 'msi'].includes(ext)) { iconName = 'cog'; iconColor = '#9CA0AC'; }
        }

        const fullPath = getFullPath(item);
        const isSelected = selectMode && !item.isDir && !item.isDrive && selectedPaths.includes(fullPath);

        return (
            <TouchableOpacity
                style={[styles.itemContainer, isSelected && styles.itemContainerSelected]}
                onPress={() => handleItemPress(item)}
                onLongPress={() => !item.isDrive && deleteItem(item)}
                activeOpacity={0.7}
            >
                {selectMode && !item.isDir && !item.isDrive ? (
                    <View style={[styles.checkboxBox, isSelected && styles.checkboxBoxActive]}>
                        {isSelected && <FontAwesome5 name="check" size={11} color="#080808" />}
                    </View>
                ) : (
                    <View style={styles.itemIconBox}>
                        <FontAwesome5 name={iconName} size={18} color={iconColor} solid={item.isDir || item.isDrive} />
                    </View>
                )}

                <View style={styles.itemInfo}>
                    <Text style={styles.itemName} numberOfLines={1}>{item.name}</Text>
                    {!item.isDrive && (
                        <Text style={styles.itemMeta}>
                            {item.isDir ? t('files.folder') : formatBytes(item.size)} {item.modTime && ` • ${new Date(item.modTime).toLocaleDateString()}`}
                        </Text>
                    )}
                </View>

                {!item.isDrive && !selectMode && (
                    <View style={styles.itemActions}>
                        {!item.isDir && (
                            <TouchableOpacity
                                style={styles.actionIconBtn}
                                onPress={() => handleSingleDownload(item)}
                                activeOpacity={0.7}
                            >
                                <FontAwesome5 name="download" size={13} color="#38BDF8" />
                            </TouchableOpacity>
                        )}
                        <TouchableOpacity
                            style={styles.actionIconBtn}
                            onPress={() => openRenameModal(item)}
                            activeOpacity={0.7}
                        >
                            <FontAwesome5 name="edit" size={12} color="#A0A5AF" />
                        </TouchableOpacity>
                        <TouchableOpacity
                            style={styles.actionIconBtn}
                            onPress={() => deleteItem(item)}
                            activeOpacity={0.7}
                        >
                            <FontAwesome5 name="trash-alt" size={13} color="#717684" />
                        </TouchableOpacity>
                    </View>
                )}
            </TouchableOpacity>
        );
    };

    const pct = Math.round(downloadState.progress * 100);
    const barColor = downloadState.status === 'done'
        ? '#22C55E'
        : downloadState.status === 'error'
            ? '#EF4444'
            : '#38BDF8';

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
                    <Text style={styles.headerTitle}>{t('files.title')}</Text>
                </View>
                <View style={styles.statusPill}>
                    <View style={[styles.statusDot, { backgroundColor: isConnected ? '#22C55E' : '#EF4444' }]} />
                    <Text style={styles.statusText}>{isConnected ? (t('home.status_connected') || 'Bağlı') : (t('home.status_disconnected') || 'Bağlantı Yok')}</Text>
                </View>
            </View>

            {/* Gelen Dosya İndirme Durum Üst Barı */}
            {downloadState.status !== 'idle' && (
                <View style={styles.downloadBanner}>
                    <View style={styles.downloadBannerTop}>
                        <View style={styles.downloadBannerLeft}>
                            <FontAwesome5
                                name={
                                    downloadState.status === 'done'
                                        ? 'check-circle'
                                        : downloadState.status === 'error'
                                            ? 'exclamation-circle'
                                            : 'arrow-circle-down'
                                }
                                size={15}
                                color={barColor}
                                style={{ marginRight: 10 }}
                            />
                            <View style={{ flex: 1 }}>
                                <Text style={styles.downloadFileName} numberOfLines={1}>
                                    {downloadState.status === 'done'
                                        ? t('files.download_saved', { count: downloadState.totalCount })
                                        : downloadState.status === 'error'
                                            ? t('files.download_err')
                                            : downloadState.currentName}
                                </Text>
                                <Text style={styles.downloadMeta}>
                                    {downloadState.status === 'downloading' && (
                                        `${downloadState.totalCount > 1 ? `(${downloadState.currentIndex}/${downloadState.totalCount}) • ` : ''}${formatBytes(downloadState.bytesWritten)}${downloadState.bytesTotal > 0 ? ` / ${formatBytes(downloadState.bytesTotal)}` : ''}`
                                    )}
                                    {downloadState.status === 'done' && t('files.download_done')}
                                </Text>
                            </View>
                        </View>

                        <View style={styles.downloadBannerRight}>
                            {downloadState.status === 'downloading' && (
                                <Text style={[styles.downloadPct, { color: barColor }]}>{pct}%</Text>
                            )}
                            <TouchableOpacity onPress={dismissOrCancelDownload} style={styles.downloadCloseBtn} activeOpacity={0.7}>
                                <FontAwesome5 name="times" size={12} color="#9CA0AC" />
                            </TouchableOpacity>
                        </View>
                    </View>

                    <View style={styles.downloadTrack}>
                        <View style={[styles.downloadFill, { width: `${pct}%`, backgroundColor: barColor }]} />
                    </View>
                </View>
            )}

            {/* Dizin Yolu */}
            <View style={styles.pathContainer}>
                {currentPath !== '' && (
                    <TouchableOpacity style={styles.upBtn} onPress={goUp} activeOpacity={0.7}>
                        <FontAwesome5 name="level-up-alt" size={14} color="#E2E8F0" />
                    </TouchableOpacity>
                )}
                <View style={styles.pathTextContainer}>
                    <Text style={styles.pathText} numberOfLines={1}>
                        {currentPath || t('files.drives')}
                    </Text>
                </View>
                {hasFilesInDir && (
                    <TouchableOpacity
                        style={[styles.selectModeBtn, selectMode && styles.selectModeBtnActive]}
                        onPress={() => {
                            setSelectMode(!selectMode);
                            setSelectedPaths([]);
                        }}
                        activeOpacity={0.7}
                    >
                        <Text style={[styles.selectModeText, selectMode && { color: '#080808' }]}>
                            {selectMode ? t('files.cancel_select') : t('files.select_mode')}
                        </Text>
                    </TouchableOpacity>
                )}
            </View>

            {/* Dizin İçi Arama Çubuğu */}
            {currentPath !== '' && (
                <View style={styles.searchBox}>
                    <FontAwesome5 name="search" size={13} color="#717684" style={{ marginRight: 10 }} />
                    <TextInput
                        style={styles.searchInput}
                        value={searchQuery}
                        onChangeText={setSearchQuery}
                        placeholder={t('files.search_ph')}
                        placeholderTextColor="#555966"
                        autoCapitalize="none"
                        autoCorrect={false}
                    />
                    {searchQuery.length > 0 && (
                        <TouchableOpacity onPress={() => setSearchQuery('')} activeOpacity={0.7}>
                            <FontAwesome5 name="times-circle" size={14} color="#717684" />
                        </TouchableOpacity>
                    )}
                </View>
            )}

            {/* 500 Öğe Limiti Uyarısı */}
            {truncatedTotal !== null && (
                <View style={styles.truncatedBanner}>
                    <FontAwesome5 name="info-circle" size={13} color="#F59E0B" style={{ marginRight: 8 }} />
                    <Text style={styles.truncatedText}>
                        {t('files.truncated_notice', { total: truncatedTotal })}
                    </Text>
                </View>
            )}

            {/* Dosya / Klasör Listesi */}
            <View style={styles.content}>
                {loading ? (
                    <ActivityIndicator size="large" color="#FFFFFF" style={{ marginTop: 50 }} />
                ) : (
                    <FlatList
                        data={searchQuery.trim()
                            ? items.filter(i => i.name.toLocaleLowerCase().includes(searchQuery.trim().toLocaleLowerCase()))
                            : items}
                        keyExtractor={(item, index) => item.name + index}
                        renderItem={renderItem}
                        contentContainerStyle={[
                            styles.listContent,
                            { paddingBottom: Math.max(insets.bottom, 16) + (selectMode && selectedPaths.length > 0 ? 90 : 30) }
                        ]}
                        showsVerticalScrollIndicator={false}
                        ListEmptyComponent={<Text style={styles.emptyText}>{t('files.empty_or_no_access')}</Text>}
                    />
                )}
            </View>

            {/* Çoklu Seçim İndirme Butonu */}
            {selectMode && selectedPaths.length > 0 && (
                <View style={[styles.multiDownloadBar, { paddingBottom: Math.max(insets.bottom, 16) + 8 }]}>
                    <TouchableOpacity
                        style={styles.multiDownloadBtn}
                        onPress={handleDownloadSelected}
                        activeOpacity={0.85}
                    >
                        <FontAwesome5 name="download" size={14} color="#080808" style={{ marginRight: 8 }} />
                        <Text style={styles.multiDownloadText}>
                            {t('files.download_selected', { count: selectedPaths.length })}
                        </Text>
                    </TouchableOpacity>
                </View>
            )}
            {/* Yeniden Adlandırma Modalı */}
            <Modal
                animationType="fade"
                transparent={true}
                visible={Boolean(renameItemTarget)}
                onRequestClose={() => setRenameItemTarget(null)}
            >
                <View style={styles.renameOverlay}>
                    <TouchableOpacity
                        style={StyleSheet.absoluteFill}
                        activeOpacity={1}
                        onPress={() => setRenameItemTarget(null)}
                    />
                    <View style={styles.renameCard}>
                        <Text style={styles.renameTitle}>{t('files.rename_title')}</Text>
                        <TextInput
                            style={styles.renameInput}
                            value={renameValue}
                            onChangeText={setRenameValue}
                            placeholder={t('files.rename_ph')}
                            placeholderTextColor="#555966"
                            autoFocus
                            selectTextOnFocus
                            onSubmitEditing={handleRenameSubmit}
                        />
                        <View style={styles.renameActions}>
                            <TouchableOpacity
                                style={styles.renameCancelBtn}
                                onPress={() => setRenameItemTarget(null)}
                                activeOpacity={0.7}
                            >
                                <Text style={styles.renameCancelText}>{t('files.cancel')}</Text>
                            </TouchableOpacity>
                            <TouchableOpacity
                                style={styles.renameSaveBtn}
                                onPress={handleRenameSubmit}
                                disabled={renaming || !renameValue.trim()}
                                activeOpacity={0.8}
                            >
                                {renaming ? (
                                    <ActivityIndicator size="small" color="#080808" />
                                ) : (
                                    <Text style={styles.renameSaveText}>{t('files.rename_save')}</Text>
                                )}
                            </TouchableOpacity>
                        </View>
                    </View>
                </View>
            </Modal>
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
    headerTitle: {
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 18,
        letterSpacing: -0.3,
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
    downloadBanner: {
        marginHorizontal: 18,
        marginBottom: 10,
        backgroundColor: '#1E1F24',
        borderRadius: 14,
        paddingHorizontal: 14,
        paddingTop: 10,
        paddingBottom: 10,
    },
    downloadBannerTop: {
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'space-between',
        marginBottom: 8,
    },
    downloadBannerLeft: {
        flex: 1,
        flexDirection: 'row',
        alignItems: 'center',
        marginRight: 10,
    },
    downloadFileName: {
        color: '#FFFFFF',
        fontSize: 13,
        fontFamily: 'PlusJakartaSans_600SemiBold',
    },
    downloadMeta: {
        color: '#9CA0AC',
        fontSize: 11,
        fontFamily: 'PlusJakartaSans_400Regular',
        marginTop: 1,
    },
    downloadBannerRight: {
        flexDirection: 'row',
        alignItems: 'center',
        gap: 8,
    },
    downloadPct: {
        fontSize: 12,
        fontFamily: 'PlusJakartaSans_700Bold',
    },
    downloadCloseBtn: {
        width: 24,
        height: 24,
        borderRadius: 12,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
    },
    downloadTrack: {
        width: '100%',
        height: 4,
        backgroundColor: '#27282F',
        borderRadius: 2,
        overflow: 'hidden',
    },
    downloadFill: {
        height: '100%',
        borderRadius: 2,
    },
    pathContainer: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        paddingHorizontal: 10,
        paddingVertical: 10,
        marginHorizontal: 18,
        borderRadius: 18,
        marginBottom: 12,
    },
    upBtn: {
        width: 32,
        height: 32,
        borderRadius: 8,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
        marginRight: 10,
    },
    pathTextContainer: {
        flex: 1,
    },
    pathText: {
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_600SemiBold',
        fontSize: 13,
    },
    selectModeBtn: {
        paddingHorizontal: 10,
        paddingVertical: 6,
        borderRadius: 8,
        backgroundColor: '#27282F',
        marginLeft: 8,
    },
    selectModeBtnActive: {
        backgroundColor: '#FFFFFF',
    },
    selectModeText: {
        color: '#E2E8F0',
        fontFamily: 'PlusJakartaSans_600SemiBold',
        fontSize: 11.5,
    },
    content: {
        flex: 1,
    },
    listContent: {
        paddingHorizontal: 18,
    },
    itemContainer: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        padding: 12,
        borderRadius: 20,
        marginBottom: 8,
    },
    itemContainerSelected: {
        backgroundColor: '#252834',
    },
    itemIconBox: {
        width: 36,
        height: 36,
        borderRadius: 8,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
        marginRight: 12,
    },
    checkboxBox: {
        width: 24,
        height: 24,
        borderRadius: 7,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
        marginRight: 14,
        marginLeft: 6,
    },
    checkboxBoxActive: {
        backgroundColor: '#38BDF8',
    },
    itemInfo: {
        flex: 1,
    },
    itemName: {
        color: '#FFFFFF',
        fontSize: 14,
        fontFamily: 'PlusJakartaSans_600SemiBold',
        marginBottom: 3,
    },
    itemMeta: {
        color: '#717684',
        fontSize: 11.5,
        fontFamily: 'PlusJakartaSans_400Regular',
    },
    itemActions: {
        flexDirection: 'row',
        alignItems: 'center',
        gap: 6,
        marginLeft: 8,
    },
    actionIconBtn: {
        width: 32,
        height: 32,
        borderRadius: 8,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
    },
    emptyText: {
        color: '#717684',
        textAlign: 'center',
        marginTop: 50,
        fontFamily: 'PlusJakartaSans_500Medium',
        fontSize: 13,
    },
    multiDownloadBar: {
        position: 'absolute',
        left: 0,
        right: 0,
        bottom: 0,
        paddingHorizontal: 18,
        paddingTop: 10,
        backgroundColor: 'rgba(8, 8, 8, 0.94)',
    },
    multiDownloadBtn: {
        backgroundColor: '#FFFFFF',
        height: 48,
        borderRadius: 14,
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'center',
    },
    multiDownloadText: {
        color: '#080808',
        fontSize: 14,
        fontFamily: 'PlusJakartaSans_700Bold',
    },
    searchBox: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: '#1E1F24',
        borderRadius: 14,
        marginHorizontal: 18,
        marginBottom: 10,
        paddingHorizontal: 14,
        height: 42,
    },
    searchInput: {
        flex: 1,
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_500Medium',
        fontSize: 13.5,
        paddingVertical: 0,
    },
    truncatedBanner: {
        flexDirection: 'row',
        alignItems: 'center',
        backgroundColor: 'rgba(245, 158, 11, 0.12)',
        borderRadius: 12,
        marginHorizontal: 18,
        marginBottom: 10,
        paddingHorizontal: 12,
        paddingVertical: 8,
    },
    truncatedText: {
        flex: 1,
        color: '#FBBF24',
        fontFamily: 'PlusJakartaSans_500Medium',
        fontSize: 12,
    },
    renameOverlay: {
        flex: 1,
        backgroundColor: 'rgba(0, 0, 0, 0.75)',
        justifyContent: 'center',
        paddingHorizontal: 24,
    },
    renameCard: {
        backgroundColor: '#1E1F24',
        borderRadius: 24,
        padding: 18,
    },
    renameTitle: {
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 16,
        marginBottom: 12,
    },
    renameInput: {
        backgroundColor: '#27282F',
        borderRadius: 12,
        paddingHorizontal: 14,
        paddingVertical: 12,
        color: '#FFFFFF',
        fontFamily: 'PlusJakartaSans_500Medium',
        fontSize: 14,
        marginBottom: 14,
    },
    renameActions: {
        flexDirection: 'row',
        gap: 10,
    },
    renameCancelBtn: {
        flex: 1,
        height: 44,
        borderRadius: 12,
        backgroundColor: '#27282F',
        alignItems: 'center',
        justifyContent: 'center',
    },
    renameCancelText: {
        color: '#9CA0AC',
        fontFamily: 'PlusJakartaSans_600SemiBold',
        fontSize: 13.5,
    },
    renameSaveBtn: {
        flex: 1,
        height: 44,
        borderRadius: 12,
        backgroundColor: '#FFFFFF',
        alignItems: 'center',
        justifyContent: 'center',
    },
    renameSaveText: {
        color: '#080808',
        fontFamily: 'PlusJakartaSans_700Bold',
        fontSize: 13.5,
    },
});

export default FileExplorerScreen;
