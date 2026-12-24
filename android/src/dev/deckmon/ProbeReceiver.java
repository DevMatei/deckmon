package dev.deckmon;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

public class ProbeReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context c, Intent i) {
        if (DeckService.instance != null) DeckService.instance.probe();
        else DeckService.start(c);
    }
}
