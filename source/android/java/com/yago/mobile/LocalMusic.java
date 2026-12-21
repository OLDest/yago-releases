package com.yago.mobile;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.media.MediaMetadataRetriever;
import android.net.Uri;
import android.os.CancellationSignal;
import android.os.ParcelFileDescriptor;
import android.provider.DocumentsContract;
import org.json.JSONArray;
import org.json.JSONObject;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayDeque;
import java.util.HashSet;
import java.util.Locale;

public final class LocalMusic {
    private static final int PICK_FOLDER = 804;
    private static volatile CancellationSignal scanning;
    private static String scanId = "";

    // Reports the persistent folder grant without reading files on the UI thread.
    public static boolean hasFolder(Context context) {
        return !context.getSharedPreferences("local-music", Context.MODE_PRIVATE).getString("folder", "").isEmpty();
    }

    // Requests read access only to the directory explicitly selected in Android's picker.
    public static void choose(Activity activity) {
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
                .putExtra(Intent.EXTRA_LOCAL_ONLY, true);
        activity.startActivityForResult(intent, PICK_FOLDER);
    }

    // Persists the chosen read grant; cancellation leaves the previously configured source intact.
    public static boolean result(Activity activity, int request, int result, Intent data) {
        if (request != PICK_FOLDER) return false;
        if (result != Activity.RESULT_OK || data == null || data.getData() == null) {
            Bridge.command("local-music-cancelled"); return true;
        }
        try {
            Uri uri = data.getData();
            activity.getContentResolver().takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
            if (!activity.getSharedPreferences("local-music", Context.MODE_PRIVATE).edit().putString("folder", uri.toString()).commit())
                throw new IllegalStateException("Не удалось сохранить папку");
            Bridge.command("local-music-selected");
        } catch (RuntimeException error) { Bridge.command("local-music-error"); }
        return true;
    }

    // Cancels an obsolete folder scan without keeping an Activity or a background executor alive.
    public static synchronized String cancel(String id) {
        if (scanning != null && scanId.equals(id)) scanning.cancel();
        return "";
    }

    // Scans supported files off the UI thread, bounding traversal and metadata to the existing queue size.
    public static String scan(Context context, String requestId) throws Exception {
        String folder = context.getSharedPreferences("local-music", Context.MODE_PRIVATE).getString("folder", "");
        if (folder.isEmpty()) throw new IllegalStateException("Сначала выберите папку с музыкой");
        CancellationSignal signal = new CancellationSignal();
        synchronized (LocalMusic.class) {
            if (scanning != null) scanning.cancel();
            scanning = signal; scanId = requestId;
        }
        JSONArray tracks = new JSONArray();
        int skipped = 0;
        try {
            Uri tree = Uri.parse(folder);
            ArrayDeque<String> directories = new ArrayDeque<>();
            HashSet<String> seen = new HashSet<>();
            directories.add(DocumentsContract.getTreeDocumentId(tree));
            while (!directories.isEmpty() && tracks.length() < 2000 && seen.size() < 1024) {
                signal.throwIfCanceled();
                String parent = directories.removeFirst();
                if (!seen.add(parent)) continue;
                Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, parent);
                String[] fields = {DocumentsContract.Document.COLUMN_DOCUMENT_ID, DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                        DocumentsContract.Document.COLUMN_MIME_TYPE, DocumentsContract.Document.COLUMN_SIZE};
                try (Cursor cursor = context.getContentResolver().query(children, fields, null, null, null, signal)) {
                    if (cursor == null) continue;
                    while (cursor.moveToNext() && tracks.length() < 2000) {
                        signal.throwIfCanceled();
                        String id = cursor.getString(0), name = cursor.getString(1), mime = cursor.getString(2);
                        if (DocumentsContract.Document.MIME_TYPE_DIR.equals(mime)) {
                            if (directories.size() < 1024) directories.addLast(id);
                            continue;
                        }
                        if (name == null) continue;
                        String lower = name.toLowerCase(Locale.ROOT);
                        if (!lower.endsWith(".mp3") && !lower.endsWith(".flac")) continue;
                        long size = cursor.isNull(3) ? 0 : cursor.getLong(3);
                        if (size <= 0 || size > 256L * 1024 * 1024) { skipped++; continue; }
                        Uri uri = DocumentsContract.buildDocumentUriUsingTree(tree, id);
                        if (uri.toString().length() > 2048) { skipped++; continue; }
                        tracks.put(metadata(context, uri, name));
                    }
                }
            }
            return new JSONObject().put("tracks", tracks).put("limited", tracks.length() == 2000 || !directories.isEmpty())
                    .put("skipped", skipped).toString();
        } finally { synchronized (LocalMusic.class) { if (scanning == signal) { scanning = null; scanId = ""; } } }
    }

    // Uses stable document IDs and bounded metadata while leaving original filenames and files unchanged.
    private static JSONObject metadata(Context context, Uri uri, String filename) throws Exception {
        String title = filename.substring(0, filename.lastIndexOf('.')), artist = "Память устройства";
        long duration = 0;
        MediaMetadataRetriever retriever = new MediaMetadataRetriever();
        try {
            retriever.setDataSource(context, uri);
            String value = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_TITLE);
            if (value != null && !value.trim().isEmpty()) title = value;
            value = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_ARTIST);
            if (value != null && !value.trim().isEmpty()) artist = value;
            value = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION);
            if (value != null) duration = Math.max(0, Long.parseLong(value));
        } catch (RuntimeException ignored) {
            // Files with missing tags are still playable by their filenames.
        } finally { retriever.release(); }
        title = title.substring(0, Math.min(title.length(), 128));
        artist = artist.substring(0, Math.min(artist.length(), 64));
        byte[] hash = MessageDigest.getInstance("SHA-256").digest(uri.toString().getBytes(StandardCharsets.UTF_8));
        StringBuilder id = new StringBuilder("local-");
        String digits="0123456789abcdef";
        for (byte value : hash) id.append(digits.charAt((value & 255) >>> 4)).append(digits.charAt(value & 15));
        return new JSONObject().put("id", id.toString()).put("title", title).put("durationMs", duration)
                .put("artists", new JSONArray().put(new JSONObject().put("name", artist)))
                .put("localUri", uri.toString());
    }

    // Transfers ownership of a read-only descriptor to Go, which closes it with its playback spool.
    public static String open(Context context, String value) throws Exception {
        Uri uri = Uri.parse(value);
        if (!"content".equals(uri.getScheme())) throw new IllegalArgumentException("Неверный адрес локального трека");
        ParcelFileDescriptor descriptor = context.getContentResolver().openFileDescriptor(uri, "r");
        if (descriptor == null) throw new IllegalStateException("Локальный файл недоступен");
        try { return Integer.toString(descriptor.detachFd()); } finally { descriptor.close(); }
    }
}
