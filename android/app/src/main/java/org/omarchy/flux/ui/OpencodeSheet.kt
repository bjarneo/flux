package org.omarchy.flux.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.omarchy.flux.core.OpencodeConfigState
import org.omarchy.flux.core.OpencodeModelChoice
import org.omarchy.flux.core.OpencodeModelRef
import org.omarchy.flux.core.filterOpencodeModels
import org.omarchy.flux.core.opencodeSummary
import org.omarchy.flux.core.pickVariantForModel

/**
 * Compact clickable row above the composer for OpenCode agents. Shows the
 * active agent, model, and effort variant, and opens [OpencodeSheet].
 */
@Composable
internal fun OpencodeConfigBar(
    state: OpencodeConfigState?,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(10.dp)
    val label = opencodeSummary(state)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 38.dp).alpha(if (enabled) 1f else DimAlpha)
            .clip(shape).background(Tn.bg).border(1.dp, Tn.line, shape)
            .clickable(enabled = enabled, onClickLabel = "Change OpenCode model and effort", role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Sym(Ic.tune, tint = Tn.blue, size = 16.dp)
        T(label, Modifier.weight(1f), size = 12, color = Tn.text, family = Mono, maxLines = 1)
        if (state?.loading == true || state?.saving == true) {
            RingSpinner(14.dp, color = Tn.blue)
        } else {
            Sym(Ic.expand, tint = Tn.sub, size = 18.dp)
        }
    }
}

/**
 * Bottom sheet to switch the agent, reasoning effort (variant), and model of
 * an OpenCode session live.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun OpencodeSheet(
    state: OpencodeConfigState?,
    canEdit: Boolean,
    lockError: String?,
    onRefresh: () -> Unit,
    onSelectAgent: (String) -> Unit,
    onSelectModel: (OpencodeModelRef) -> Unit,
    onDismiss: () -> Unit,
) {
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var query by remember { mutableStateOf("") }
    val models = state?.models.orEmpty()
    val filtered = remember(models, query) { filterOpencodeModels(models, query) }
    val busy = state?.saving == true
    val curModel = state?.model
    val activeChoice = state?.activeModel
    val variants = activeChoice?.variants.orEmpty()

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheet,
        shape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
        containerColor = Tn.tile,
        contentColor = Tn.text,
        scrimColor = Color(0x99080808),
        dragHandle = {
            Box(Modifier.fillMaxWidth().padding(top = 10.dp, bottom = 4.dp), contentAlignment = Alignment.Center) {
                Box(Modifier.size(32.dp, 4.dp).clip(RoundedCornerShape(2.dp)).background(Tn.lineHi))
            }
        },
    ) {
        Column(
            Modifier.fillMaxWidth().fillMaxHeight(0.84f).padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                T("OpenCode", Modifier.weight(1f).semantics { heading() }, size = 17, weight = FontWeight.SemiBold)
                if (state?.loading == true || busy) {
                    RingSpinner(18.dp, color = Tn.blue)
                } else {
                    Box(
                        Modifier.size(40.dp).clip(CircleShape).clickable(onClickLabel = "Refresh", role = Role.Button, onClick = onRefresh)
                            .semantics { contentDescription = "Refresh" },
                        contentAlignment = Alignment.Center,
                    ) { Sym(Ic.refresh, tint = Tn.sub, size = 20.dp) }
                }
                Box(
                    Modifier.size(40.dp).clip(CircleShape).clickable(onClickLabel = "Close", role = Role.Button, onClick = onDismiss)
                        .semantics { contentDescription = "Close" },
                    contentAlignment = Alignment.Center,
                ) { Sym(Ic.close, tint = Tn.sub, size = 22.dp) }
            }

            val problem = lockError ?: state?.error
            if (problem != null) {
                Column(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(Tn.bg).border(1.dp, Tn.red, RoundedCornerShape(10.dp))
                        .padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    T(problem, size = 13, color = Tn.red, lineHeight = 1.35f)
                    if (state?.loaded != true) {
                        TextAction("Try again", onRefresh, size = 13)
                    }
                }
            }

            when {
                state == null || (state.loading && !state.loaded) -> {
                    LineSkeleton("Loading OpenCode settings", Modifier.padding(6.dp), lines = listOf(0.5f, 0.85f, 0.7f, 0.6f))
                }
                !state.loaded -> {
                    T("No OpenCode settings available for this session.", Modifier.padding(horizontal = 4.dp), size = 14, color = Tn.sub)
                }
                else -> {
                    if (state.agents.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            T("Agent", size = 12, color = Tn.sub, weight = FontWeight.Medium)
                            FlowRow(
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                for (a in state.agents) {
                                    val selected = a.id == state.agent
                                    OpencodeChip(a.name, selected = selected, enabled = canEdit && !busy) {
                                        if (!selected) onSelectAgent(a.id)
                                    }
                                }
                            }
                        }
                    }

                    if (curModel != null && variants.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            T("Effort", size = 12, color = Tn.sub, weight = FontWeight.Medium)
                            FlowRow(
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                val curVar = curModel.variant.takeUnless { it == "default" }.orEmpty()
                                val options = listOf("" to "Default") + variants.map { it to it }
                                for ((wire, label) in options) {
                                    val selected = wire == curVar
                                    OpencodeChip(label, selected = selected, enabled = canEdit && !busy) {
                                        if (!selected) {
                                            onSelectModel(curModel.copy(variant = wire.ifEmpty { "default" }))
                                        }
                                    }
                                }
                            }
                        }
                    }

                    if (models.isNotEmpty()) {
                        T("Model", size = 12, color = Tn.sub, weight = FontWeight.Medium)
                        OutlinedTextField(
                            value = query,
                            onValueChange = { query = it },
                            modifier = Modifier.fillMaxWidth(),
                            placeholder = { T("Search models or providers", color = Tn.sub, size = 13) },
                            colors = OutlinedTextFieldDefaults.colors(focusedBorderColor = Tn.blue, unfocusedBorderColor = Tn.dim),
                            leadingIcon = { Sym(Ic.search, tint = Tn.dim, size = 18.dp) },
                            trailingIcon = if (query.isEmpty()) null else { { ClearKey({ query = "" }, "Clear search") } },
                            textStyle = TextStyle(color = Tn.text, fontFamily = Mono, fontSize = 13.sp),
                            shape = TileShape,
                            singleLine = true,
                            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
                        )
                        LazyColumn(
                            Modifier.weight(1f).fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            items(filtered, key = { "${it.provider}/${it.id}" }) { m ->
                                val selected = curModel?.id == m.id && curModel.provider == m.provider
                                OpencodeModelRow(m, selected = selected, enabled = canEdit && !busy) {
                                    if (!selected) {
                                        val nextVar = pickVariantForModel(m, curModel?.variant.orEmpty())
                                        onSelectModel(OpencodeModelRef(m.id, m.provider, nextVar))
                                    }
                                }
                            }
                            if (filtered.isEmpty()) {
                                item {
                                    T("No model matches \"$query\".", Modifier.padding(8.dp), size = 13, color = Tn.sub)
                                }
                            }
                        }
                    }
                }
            }
            Box(Modifier.height(8.dp))
        }
    }
}

@Composable
private fun OpencodeChip(label: String, selected: Boolean, enabled: Boolean, onClick: () -> Unit) {
    val shape = RoundedCornerShape(10.dp)
    Box(
        Modifier.heightIn(min = 38.dp).alpha(if (enabled) 1f else DimAlpha).clip(shape)
            .background(if (selected) Tn.accentTile else Tn.bg)
            .border(1.dp, if (selected) Tn.blue else Tn.line, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        T(label, size = 13, color = if (selected) Tn.blue else Tn.text, weight = if (selected) FontWeight.SemiBold else FontWeight.Medium)
    }
}

@Composable
private fun OpencodeModelRow(m: OpencodeModelChoice, selected: Boolean, enabled: Boolean, onClick: () -> Unit) {
    val shape = RoundedCornerShape(10.dp)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 52.dp).alpha(if (enabled) 1f else DimAlpha).clip(shape)
            .background(if (selected) Tn.accentTile else Tn.bg)
            .border(1.dp, if (selected) Tn.blue else Tn.line, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                if (m.favorite) Sym(Ic.starFill, tint = Tn.yellow, size = 14.dp)
                T(m.name, size = 14, weight = if (selected) FontWeight.SemiBold else FontWeight.Medium, maxLines = 1)
                if (m.recent && !m.favorite) T("recent", size = 11, color = Tn.blue, family = Mono)
            }
            val sub = listOfNotNull(
                m.providerName.ifEmpty { m.provider },
                m.id.takeIf { it != m.name },
                if (m.variants.isNotEmpty()) "${m.variants.size} efforts" else null,
            ).joinToString(" · ")
            T(sub, size = 11, color = Tn.sub, family = Mono, maxLines = 1)
        }
        if (selected) Sym(Ic.check, tint = Tn.blue, size = 18.dp)
    }
}
