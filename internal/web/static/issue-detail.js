document.addEventListener('alpine:init', () => {
  Alpine.data('issueDrawer', () => ({
    invoker: null,

    async openIssue(event) {
      this.invoker = event.currentTarget;
      const drawer = this.$refs.drawer;
      const detail = this.$refs.detail;
      const status = document.createElement('p');
      status.setAttribute('role', 'status');
      status.textContent = 'Loading issue details…';
      detail.replaceChildren(status);
      drawer.showModal();
      try {
        await htmx.ajax('GET', event.currentTarget.dataset.detailUrl, { source: drawer, target: detail });
      } catch {
        // htmx can also reject before it starts the request.
      }
      // htmx reports network failures without rejecting. A successful swap
      // or a newer request removes this request's status element.
      if (drawer.open && status.parentNode === detail) {
        status.textContent = 'Could not load issue details. Close and try again.';
      }
    },

    restoreFocus() {
      if (this.$refs.drawer.open) return;
      // The native dialog restores focus unless a table swap removed the button.
      if (this.invoker && !this.invoker.isConnected) {
        document.getElementById('q').focus();
      }
      this.invoker = null;
    },
  }));

  Alpine.data('copyLocation', () => ({
    feedback: '',
    timer: undefined,

    async copy() {
      this.feedback = '';
      try {
        await navigator.clipboard.writeText(this.$refs.location.value);
        this.feedback = 'Copied';
      } catch {
        this.feedback = 'Copy failed. Use the Location field to copy manually.';
      }
      clearTimeout(this.timer);
      if (this.feedback === 'Copied') {
        this.timer = setTimeout(() => { this.feedback = ''; }, 4000);
      }
    },

    destroy() {
      clearTimeout(this.timer);
    },
  }));
});
