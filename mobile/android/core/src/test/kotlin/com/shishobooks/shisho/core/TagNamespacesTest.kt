package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * Tag namespaces split tag names as the web does
 * (`app/utils/tagNamespaces.test.ts`) and the server filters by them
 * (`pkg/tags/namespaces.go`).
 */
class TagNamespacesTest {
    private val namespaces = listOf("Circle", "Magazine")

    @Test
    fun splitsATagWithOrWithoutASpaceAfterTheColon() {
        assertEquals(SplitTag("Circle", "Moon Factory"), TagNamespaces.split("Circle: Moon Factory", namespaces))
        assertEquals(SplitTag("Circle", "Apple Lab"), TagNamespaces.split("Circle:Apple Lab", namespaces))
    }

    @Test
    fun matchesTheNamespaceCaseInsensitivelyAndReportsItAsConfigured() {
        assertEquals(SplitTag("Circle", "Neko"), TagNamespaces.split("circle: Neko", namespaces))
    }

    @Test
    fun leavesOtherTagsPlain() {
        for (name in listOf("Full Color", "Circle:", "Circle:   ", "Circles: Plural", "Star Wars: The Clone Wars")) {
            assertEquals(SplitTag(null, name), TagNamespaces.split(name, namespaces), name)
        }
    }

    @Test
    fun foldsOnlyAsciiLettersAsTheServerDoes() {
        assertNull(TagNamespaces.split("ÉCOLE: Foo", listOf("école")).namespace)
        assertEquals("école", TagNamespaces.split("école: Foo", listOf("école")).namespace)
        assertEquals("École", TagNamespaces.split("ÉCOLE: Foo", listOf("École")).namespace)
    }

    @Test
    fun leavesEveryTagPlainWithNoNamespaces() {
        assertEquals(SplitTag(null, "Circle: Foo"), TagNamespaces.split("Circle: Foo", emptyList()))
    }

    @Test
    fun groupsABooksTagsIntoTagsThenEachNamespaceInTheLibrarysOrder() {
        val groups = TagNamespaces.group(listOf("Magazine: Comic Bloom", "Full Color", "Circle: Moon Factory", "Romance"), { it }, namespaces)
        assertEquals(listOf(null, "Circle", "Magazine"), groups.map { it.namespace })
        assertEquals(listOf(listOf("Full Color", "Romance"), listOf("Moon Factory"), listOf("Comic Bloom")), groups.map { row -> row.tags.map { it.second } })
    }

    @Test
    fun aNamespaceWithNoTagsOnTheBookHasNoRow() {
        assertEquals(listOf<String?>("Circle"), TagNamespaces.group(listOf("Circle: Moon Factory"), { it }, namespaces).map { it.namespace })
    }

    @Test
    fun everyLibrarysNamespacesOnceInTheirOrder() {
        assertEquals(listOf("Circle", "Source", "Magazine"), TagNamespaces.merged(listOf(listOf("Circle", "Source"), listOf("source", "Magazine"), emptyList())))
    }

    @Test
    fun aScopeHoldsTheTagsInIt() {
        assertTrue(TagScope.All.contains(null))
        assertTrue(TagScope.All.contains("Circle"))
        assertTrue(TagScope.Plain.contains(null))
        assertFalse(TagScope.Plain.contains("Circle"))
        assertTrue(TagScope.Namespace("Circle").contains("circle"), "as the server compares namespaces")
        assertFalse(TagScope.Namespace("Circle").contains(null))
        assertFalse(TagScope.Namespace("Circle").contains("Magazine"))
    }

    @Test
    fun searchIgnoresCaseAndAccents() {
        assertTrue(containsIgnoringAccents("Épique", "epi"))
        assertTrue(containsIgnoringAccents("Epique", "ÉPI"))
        assertFalse(containsIgnoringAccents("Épique", "epo"))
    }
}
