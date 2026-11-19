import MavioDesign
import MavioKit
import NukeUI
import SwiftUI

#if os(iOS) || os(tvOS)

    /// A JAV work's sample images as a shelf of thumbnails, each opening them
    /// all full screen at its own (docs/jav.md §13).
    public struct SampleShelf: View {
        private let samples: [Artwork]
        @State private var shown: SampleIndex?
        @Environment(\.theme) private var theme

        /// The shelf of samples, none when there are none.
        public init(samples: [Artwork]) {
            self.samples = samples
        }

        /// The shelf.
        public var body: some View {
            if !samples.isEmpty {
                Shelf(MavioStrings.itemSamples) {
                    ForEach(Array(samples.enumerated()), id: \.offset) { index, sample in
                        Button {
                            shown = SampleIndex(index)
                        } label: {
                            ArtworkView(sample.url, title: MavioStrings.itemSamples)
                                .frame(width: theme.layout.thumbnail, height: theme.layout.thumbnail * 2 / 3)
                                .clipShape(.rect(cornerRadius: MavioRadius.md))
                        }
                        .buttonStyle(.plain)
                    }
                }
                .fullScreenCover(item: $shown) { start in
                    SampleViewer(samples: samples, start: start.id)
                }
            }
        }

    }

    /// The index of a sample shown full screen.
    public struct SampleIndex: Identifiable {
        /// The index.
        public let id: Int

        /// The sample at index.
        public init(_ id: Int) { self.id = id }
    }

    /// A JAV work's samples full screen on black, paged, from the one chosen.
    public struct SampleViewer: View {
        private let samples: [Artwork]
        @State private var start: Int
        @Environment(\.dismiss) private var dismiss

        /// The samples from the one at start.
        public init(samples: [Artwork], start: Int) {
            self.samples = samples
            self._start = State(initialValue: start)
        }

        /// The pages of samples.
        public var body: some View {
            TabView(selection: $start) {
                ForEach(Array(samples.enumerated()), id: \.offset) { index, sample in
                    LazyImage(url: URL(string: sample.url)) { state in
                        if let image = state.image {
                            image.resizable().scaledToFit()
                        } else if state.error == nil {
                            ProgressView()
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .tag(index)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .always))
            .background(Color.black.ignoresSafeArea())
            .overlay(alignment: .topTrailing) { close }
        }

        /// Closes the samples on a touch screen; a remote's Menu button does on
        /// Apple TV.
        @ViewBuilder private var close: some View {
            #if os(iOS)
                Button {
                    dismiss()
                } label: {
                    Icon("close", size: 18).foregroundStyle(.white).padding(10)
                        .background(.black.opacity(0.5), in: Circle())
                }
                .accessibilityLabel(MavioStrings.actionClose)
                .padding()
            #endif
        }
    }
#endif
