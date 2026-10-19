package com.secondbrain.android.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class PlainLinksTest {
    @Test fun stripsLinks() {
        assertEquals("Edit oracle and this book", plainLinks("Edit [[oracle]] and [[Deep Work|this book]]"))
        assertEquals("see Zettel", plainLinks("see [[ideas/Zettel#Why]]".replace("ideas/", "")))
    }
}
