package com.secondbrain.android.ui

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Chat
import androidx.compose.material.icons.outlined.Dashboard
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Inbox
import androidx.compose.material.icons.outlined.SmartToy
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.collectAsState
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.navigation.NavGraph.Companion.findStartDestination
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import com.secondbrain.android.brain
import java.net.URLDecoder
import java.net.URLEncoder

private data class Tab(val route: String, val label: String, val icon: ImageVector, val color: () -> androidx.compose.ui.graphics.Color)

// Colours are read when drawn, so they follow the server's theme.
private val tabs = listOf(
    Tab("home", "HQ", Icons.Outlined.Dashboard) { Neon.Cyan },
    Tab("inbox", "Inbox", Icons.Outlined.Inbox) { Neon.Lime },
    Tab("notes", "Notes", Icons.Outlined.Description) { Neon.Periwinkle },
    Tab("chat", "Chat", Icons.AutoMirrored.Outlined.Chat) { Neon.Magenta },
    Tab("agents", "Agents", Icons.Outlined.SmartToy) { Neon.Violet },
)

fun NavHostController.openNote(path: String) = navigate("note/" + URLEncoder.encode(path, "UTF-8"))

@Composable
fun BrainNavHost(openOnStart: String = "") = GridBackdrop { BrainNavContent(openOnStart) }

@Composable
private fun BrainNavContent(openOnStart: String) {
    val nav = rememberNavController()
    val entry by nav.currentBackStackEntryAsState()
    val route = entry?.destination?.route
    val settings = LocalContext.current.brain.settings
    val pairing by LocalContext.current.brain.pendingPairing.collectAsState()

    Scaffold(
        containerColor = androidx.compose.ui.graphics.Color.Transparent,
        bottomBar = {
            if (tabs.any { it.route == route }) NavigationBar(
                containerColor = Neon.Void,
                modifier = Modifier.drawBehind {
                    drawLine(androidx.compose.ui.graphics.Brush.horizontalGradient(listOf(Neon.Cyan, Neon.Magenta, Neon.Violet)),
                        androidx.compose.ui.geometry.Offset(0f, 0f), androidx.compose.ui.geometry.Offset(size.width, 0f), 2f)
                },
            ) {
                tabs.forEach { tab ->
                    NavigationBarItem(
                        colors = androidx.compose.material3.NavigationBarItemDefaults.colors(
                            selectedIconColor = Neon.Void, indicatorColor = tab.color(),
                            selectedTextColor = tab.color(), unselectedIconColor = Neon.Dim, unselectedTextColor = Neon.Faint,
                        ),
                        selected = route == tab.route,
                        onClick = {
                            nav.navigate(tab.route) {
                                popUpTo(nav.graph.findStartDestination().id) { saveState = true }
                                launchSingleTop = true
                                restoreState = true
                            }
                        },
                        icon = { Icon(tab.icon, null) },
                        label = { Text(tab.label.uppercase(), style = androidx.compose.material3.MaterialTheme.typography.labelSmall) },
                    )
                }
            }
        },
    ) { padding ->
        val open: (String) -> Unit = { nav.openNote(it) }
        val toSettings = { nav.navigate("settings") }
        // Only the bottom bar's space is used here; each screen's own TopAppBar
        // handles the status bar, so don't mark the top inset as consumed.
        val bottom = PaddingValues(bottom = padding.calculateBottomPadding())
        LaunchedEffect(pairing) { if (pairing != null && route != "settings") nav.navigate("settings") }
        NavHost(nav, startDestination = "home", modifier = Modifier.padding(bottom).consumeWindowInsets(bottom)) {
            composable("home") {
                // First launch: nothing to talk to yet, so go to Settings. This runs inside the
                // graph — navigating from outside NavHost races the graph being set.
                LaunchedEffect(Unit) {
                    if (!settings.config.value.isConfigured) nav.navigate("settings")
                    else if (openOnStart.isNotEmpty()) nav.openNote(openOnStart)
                }
                MissionControlScreen(onOpen = open, onSettings = toSettings,
                    onGo = { r -> nav.navigate(r) { popUpTo(nav.graph.findStartDestination().id) { saveState = true }; launchSingleTop = true; restoreState = true } })
            }
            composable("inbox") { InboxScreen(onOpen = open) }
            composable("notes") { NotesScreen(onOpen = open, onSettings = toSettings, onSearch = { nav.navigate("search") }) }
            composable("search") { SearchScreen(onOpen = open) }
            composable("chat") { ChatScreen(onOpen = open) }
            composable("agents") { AgentsScreen(onOpen = open) }
            composable("settings") { SettingsScreen(onBack = { if (!nav.popBackStack()) nav.navigate("home") }) }
            composable("note/{path}") { e ->
                val path = URLDecoder.decode(e.arguments?.getString("path").orEmpty(), "UTF-8")
                NoteScreen(path = path, onOpen = open, onBack = { nav.popBackStack() })
            }
        }
    }
}
