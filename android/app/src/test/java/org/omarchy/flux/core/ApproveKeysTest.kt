package org.omarchy.flux.core

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ApproveKeysTest {
    @Test
    fun detectsNotAuthenticated() {
        val e = Exception("android.security.KeyStoreException: Key user not authenticated (internal Keystore code: -26 message: x)")
        assertTrue(ApproveKeys.isNotAuthenticated(RuntimeException("wrap", e)))
        assertTrue(ApproveKeys.isNotAuthenticated(Exception("internal Keystore code: -26")))
    }

    @Test
    fun ignoresOtherErrors() {
        assertFalse(ApproveKeys.isNotAuthenticated(Exception("internal Keystore code: -62")))
        assertFalse(ApproveKeys.isNotAuthenticated(Exception()))
    }
}
