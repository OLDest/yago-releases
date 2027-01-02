package com.yago.mobile;

import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.speech.RecognizerIntent;
import java.util.ArrayList;

public final class VoiceSearch {
    private static final int REQUEST = 7314;

    // Opens Android speech recognition on request.
    public static void start(Activity owner) {
        Intent intent = new Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH);
        intent.putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM);
        intent.putExtra(RecognizerIntent.EXTRA_MAX_RESULTS, 1);
        try {
            owner.startActivityForResult(intent, REQUEST);
        } catch (ActivityNotFoundException | SecurityException e) {
            Bridge.command("voice::unavailable");
        }
    }

    // Returns only the recognized text or a completion status to the Go controller.
    public static boolean result(int request, int status, Intent data) {
        if (request != REQUEST) return false;
        if (status != Activity.RESULT_OK) {
            Bridge.command(status == Activity.RESULT_CANCELED ? "voice::cancel" : "voice:");
            return true;
        }
        ArrayList<String> matches = data == null ? null : data.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS);
        String text = matches == null || matches.isEmpty() || matches.get(0) == null ? "" : matches.get(0).trim();
        Bridge.command("voice:" + text.substring(0, Math.min(text.length(), 512)));
        return true;
    }
}
