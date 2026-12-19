package org.omarchy.flux.ui

import android.os.Build
import android.os.Bundle
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.util.Log
import android.view.MotionEvent
import androidx.activity.compose.setContent
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG
import androidx.biometric.BiometricPrompt
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import org.omarchy.flux.R
import org.omarchy.flux.core.ApproveAtOnce
import org.omarchy.flux.core.ApproveKeys
import org.omarchy.flux.core.ApproveMessage
import org.omarchy.flux.core.ApproveRequest
import org.omarchy.flux.core.Approvals
import org.omarchy.flux.core.FluxCore
import java.security.Signature
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * The Approve screen: 1 request from a computer, with Approve and Deny.
 * Approve opens BiometricPrompt, and the phone signs only after a strong
 * biometric. It shows over the lock screen, like the ring screen. Windows
 * of other apps hide while it shows, and a tap that such a window covered
 * does not approve. docs/approve.md is the security design.
 */
class ApproveActivity : FragmentActivity() {
    private sealed interface Phase {
        data object Ask : Phase
        data object Working : Phase
        data class Enrolled(val code: String) : Phase
        data class Failed(val message: String) : Phase
    }

    private val phase = mutableStateOf<Phase>(Phase.Ask)
    private lateinit var prompt: BiometricPrompt
    private var onSigned: ((Signature) -> Unit)? = null

    // The request of the open fingerprint check. A failure of the check or of the signature goes to its computer.
    private var signing: ApproveRequest? = null

    // The new key of an enrollment until the computer gets it. A cancel deletes it, and the old key stays.
    private var pending: ApproveKeys.Pending? = null

    // True when a window of another app covered this window during the last touch.
    private var touchObscured = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        FluxCore.init(this)
        Overlays.hide(window, true)
        // BiometricPrompt must exist before the activity starts.
        prompt = BiometricPrompt(this, ContextCompat.getMainExecutor(this), object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                val s = result.cryptoObject?.signature
                val done = onSigned
                val r = signing
                onSigned = null
                signing = null
                if (done == null || r == null) return
                // Each failure goes to the computer, so the command stops at once and prints the reason.
                if (s == null) {
                    discardPending()
                    fail(r, "The fingerprint check gave no key")
                    return
                }
                try {
                    done(s)
                } catch (e: Exception) {
                    Log.w(TAG, "signing failed", e)
                    val retry = pending?.strongBox == true && ApproveKeys.isNotAuthenticated(e)
                    discardPending()
                    if (retry) {
                        // This phone does not accept the fingerprint check for a StrongBox key. Use a key in the main secure hardware.
                        // start() cannot open the prompt while another app draws over Flux. The old key is gone, so fail
                        // the request at once. A new tap on Approve would start a StrongBox key again.
                        if (touchObscured) {
                            fail(r, "Another app draws over Flux. Close that app, then enroll again with: sudo flux-cli approve enroll")
                        } else {
                            start(r, strongBox = false)
                        }
                        return
                    }
                    val what = if (ApproveKeys.isNotAuthenticated(e)) {
                        "The phone did not accept the fingerprint check for the approval key"
                    } else {
                        "The phone could not sign the request"
                    }
                    fail(r, ApproveMessage.failure(what, e))
                }
            }

            override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                val r = signing
                onSigned = null
                signing = null
                discardPending()
                when (errorCode) {
                    // A cancel keeps the request open, so the user can approve or deny it again.
                    BiometricPrompt.ERROR_NEGATIVE_BUTTON, BiometricPrompt.ERROR_USER_CANCELED, BiometricPrompt.ERROR_CANCELED -> phase.value = Phase.Ask
                    else -> if (r != null) fail(r, errString.toString()) else phase.value = Phase.Failed(errString.toString())
                }
            }
        })
        setContent { TiledTheme { Screen() } }
    }

    override fun onDestroy() {
        discardPending()
        super.onDestroy()
    }

    override fun onResume() {
        super.onResume()
        openAtOnce()
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) openAtOnce()
    }

    /**
     * Opens the fingerprint prompt with no tap when [ApproveAtOnce] allows it.
     * The prompt is the one that Approve opens. A cancel keeps the screen,
     * and the prompt does not open again for the same request.
     */
    private fun openAtOnce() {
        val r = Approvals.current.value ?: return
        if (phase.value != Phase.Ask || signing != null) return
        val open = ApproveAtOnce.shouldOpen(
            enabled = FluxCore.state.value.approveAtOnce,
            kind = r.kind,
            sdk = Build.VERSION.SDK_INT,
            resumed = lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED),
            focused = hasWindowFocus(),
            requestId = r.id,
            openedFor = r.id.takeIf { ApproveAtOnce.wasOpened(it) },
        )
        if (!open) return
        // The record lives as long as the process, so a new screen for the same request does not open the prompt again.
        ApproveAtOnce.markOpened(r.id)
        start(r)
    }

    override fun dispatchTouchEvent(ev: MotionEvent): Boolean {
        when (ev.actionMasked) {
            MotionEvent.ACTION_DOWN -> touchObscured = Overlays.obscured(ev)
            MotionEvent.ACTION_UP -> touchObscured = touchObscured || Overlays.obscured(ev)
        }
        return super.dispatchTouchEvent(ev)
    }

    /** Deletes the new key of an enrollment that did not end. The old key stays. */
    private fun discardPending() {
        pending?.let { ApproveKeys.discard(it) }
        pending = null
    }

    @Composable
    private fun Screen() {
        val current by Approvals.current.collectAsStateWithLifecycle()
        val shown = track(current)
        val p by phase
        // The request ends: approved, denied, cancelled by the computer, or
        // timed out. The key code of an enrollment stays on screen.
        LaunchedEffect(current, p) {
            if (current == null && p !is Phase.Enrolled && p !is Phase.Failed) finish()
        }
        // A new request can arrive while the screen is already in front.
        LaunchedEffect(current?.id) { openAtOnce() }
        Box(Modifier.fillMaxSize().systemBarsPadding().padding(24.dp), contentAlignment = Alignment.Center) {
            when (val ph = p) {
                is Phase.Enrolled -> EnrolledView(ph.code)
                is Phase.Failed -> FailedView(ph.message)
                else -> shown?.let { AskView(it, working = ph == Phase.Working) }
            }
        }
    }

    // The request that the screen shows. It stays while the flow updates.
    private var last: ApproveRequest? = null

    private fun track(r: ApproveRequest?): ApproveRequest? {
        if (r != null) last = r
        return last
    }

    @Composable
    private fun AskView(r: ApproveRequest, working: Boolean) {
        val scheme = MaterialTheme.colorScheme
        // At a large font size, the request scrolls. The warning, Approve, and Deny stay on screen below it.
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Column(
                Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                IconBadge(R.drawable.ic_fingerprint, size = 88.dp)
                Spacer(Modifier.height(4.dp))
                Text(ApproveMessage.question(r), style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center)
                val details = buildList {
                    if (r.kind == ApproveRequest.Kind.Approve) {
                        if (r.tty.isNotEmpty()) add("Terminal: ${r.tty}")
                        if (r.rhost.isNotEmpty()) add("From: ${r.rhost}")
                        add("Asked at ${SimpleDateFormat("HH:mm:ss", Locale.getDefault()).format(Date(r.time * 1000))} by ${r.computerName}")
                    } else {
                        add("Flux makes a key for ${r.computerName}. Each approval then needs your fingerprint.")
                    }
                }
                for (d in details) {
                    Text(d, style = MaterialTheme.typography.bodyMedium, color = scheme.onSurfaceVariant, textAlign = TextAlign.Center)
                }
            }
            val replaces = remember(r.computerId, r.kind) { r.kind == ApproveRequest.Kind.Enroll && ApproveKeys.has(r.computerId) }
            if (replaces) {
                Text(
                    "This replaces the current approval key for ${r.computerName}.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = scheme.error,
                    textAlign = TextAlign.Center,
                )
            }
            if (r.kind == ApproveRequest.Kind.Approve) {
                Text(
                    "Approve only if you just typed the command.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = scheme.error,
                    textAlign = TextAlign.Center,
                )
            }
            Spacer(Modifier.height(8.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedButton(onClick = { deny(r) }, enabled = !working) { Text("Deny") }
                Button(onClick = { start(r) }, enabled = !working, contentPadding = ButtonDefaults.ButtonWithIconContentPadding) {
                    Sym(R.drawable.ic_fingerprint, size = ButtonDefaults.IconSize)
                    Spacer(Modifier.size(ButtonDefaults.IconSpacing))
                    Text(if (r.kind == ApproveRequest.Kind.Approve) "Approve" else "Enroll")
                }
            }
        }
    }

    @Composable
    private fun EnrolledView(code: String) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
            IconBadge(R.drawable.ic_fingerprint, size = 88.dp)
            Text("Compare the key code", style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center)
            Text(
                "Check that the terminal shows this code. Then type y in the terminal.",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
            Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest, modifier = Modifier.fillMaxWidth()) {
                Text(
                    code,
                    Modifier.padding(vertical = 16.dp),
                    style = MaterialTheme.typography.headlineMedium.copy(fontFamily = Mono, letterSpacing = 2.sp),
                    color = MaterialTheme.colorScheme.primary,
                    textAlign = TextAlign.Center,
                )
            }
            Button(onClick = { finish() }) { Text("Done") }
        }
    }

    @Composable
    private fun FailedView(message: String) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
            IconBadge(Ic.error, size = 72.dp)
            Text(message, style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
            if (last?.kind != ApproveRequest.Kind.Enroll) {
                Text(
                    "The computer asks for the password.",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
            }
            Button(onClick = { finish() }) { Text("Close") }
        }
    }

    private fun deny(r: ApproveRequest) {
        Approvals.deny(FluxCore, r)
        finish()
    }

    private fun fail(r: ApproveRequest, message: String) {
        Approvals.fail(FluxCore, r, message)
        phase.value = Phase.Failed(message)
    }

    private fun start(r: ApproveRequest, strongBox: Boolean = true) {
        if (touchObscured) {
            FluxCore.toast("Another app draws over Flux. Close that app, then approve.")
            return
        }
        if (BiometricManager.from(this).canAuthenticate(BIOMETRIC_STRONG) != BiometricManager.BIOMETRIC_SUCCESS) {
            fail(r, "Set up a fingerprint in the phone settings first.")
            return
        }
        phase.value = Phase.Working
        discardPending()
        val key: ApproveKeys.Pending?
        val signature: Signature
        try {
            key = if (r.kind == ApproveRequest.Kind.Enroll) ApproveKeys.create(r.computerId, strongBox).also { pending = it } else null
            signature = if (key != null) ApproveKeys.signer(key) else ApproveKeys.signer(r.computerId)
        } catch (e: KeyPermanentlyInvalidatedException) {
            ApproveKeys.delete(r.computerId)
            pending = null
            fail(r, "The fingerprints on the phone changed. Enroll again with: sudo flux-cli approve enroll")
            return
        } catch (e: Exception) {
            Log.w(TAG, "the approval key failed", e)
            discardPending()
            fail(r, ApproveMessage.failure("The phone could not use its approval key", e))
            return
        }
        onSigned = { s ->
            if (key == null) {
                s.update(ApproveMessage.approval(r))
                Approvals.approve(FluxCore, r, s.sign())
                finish()
            } else {
                s.update(ApproveMessage.enrollment(r, key.spki))
                // The old key stays until the new key reaches the computer.
                if (Approvals.enrolled(FluxCore, r, key.spki, s.sign())) {
                    ApproveKeys.commit(key)
                    pending = null
                    phase.value = Phase.Enrolled(ApproveMessage.fingerprint(key.spki))
                } else {
                    discardPending()
                    phase.value = Phase.Failed("The new key did not reach ${r.computerName}. The old key stays.")
                }
            }
        }
        // The prompt shows the terminal too, because the user must approve the request that the screen showed.
        val where = listOfNotNull(
            r.tty.takeIf { it.isNotEmpty() }?.let { "Terminal: $it" },
            r.rhost.takeIf { it.isNotEmpty() }?.let { "From: $it" },
        ).joinToString(" · ")
        val info = BiometricPrompt.PromptInfo.Builder()
            .setTitle(if (key == null) "Approve ${r.service}" else "Enroll this phone")
            .setSubtitle("For ${r.user} on ${r.host}")
            .apply { if (key == null && where.isNotEmpty()) setDescription(where) }
            .setNegativeButtonText("Cancel")
            .setAllowedAuthenticators(BIOMETRIC_STRONG)
            .setConfirmationRequired(true)
            .build()
        signing = r
        prompt.authenticate(info, BiometricPrompt.CryptoObject(signature))
    }

    private companion object {
        const val TAG = "FluxApprove"
    }
}
