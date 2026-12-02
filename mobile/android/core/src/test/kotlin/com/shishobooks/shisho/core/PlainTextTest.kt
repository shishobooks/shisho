package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

class PlainTextTest {
    @Test
    fun keepsTextWithoutTags() = assertEquals("A & B", plainText("A & B"))

    @Test
    fun breaksLinesAndDropsTags() =
        assertEquals("One\nTwo & <three>\n\nFour", plainText("<p>One<br/>Two &amp; &lt;three&gt;</p><p><b>Four</b></p>"))

    @Test
    fun anEscapedEntityStaysText() = assertEquals("&lt;", plainText("<i>&amp;lt;</i>"))
}
