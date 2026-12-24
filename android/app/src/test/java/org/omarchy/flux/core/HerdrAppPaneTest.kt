package org.omarchy.flux.core

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HerdrAppPaneTest {
    @Test
    fun theHerdrAppPanesAreQualified() {
        assertTrue(herdrAppPane("herdr-app/t4"))
        assertTrue(herdrAppPane("herdr-app/yoga/t1"))
        assertFalse(herdrAppPane("t4"))
        assertFalse(herdrAppPane("w5:p1"))
        assertFalse(herdrAppPane("herdr-app"))
        assertFalse(herdrAppPane("work/herdr-app/t4"))
    }
}
